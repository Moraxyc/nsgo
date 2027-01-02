package dev.oneo.nsgo;

import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.ServiceConnection;
import android.os.Bundle;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.Message;
import android.os.Messenger;
import android.os.RemoteException;
import android.util.Log;
import java.util.function.BiConsumer;

/** A single GMS Messenger exchange. Bind, send, reply and timeout run on the main looper. */
final class GmsRequest implements ServiceConnection {
    static final int SEND = 1, BROADCAST_ACK = 2, RPC_ACK = 3;
    private static final String TAG = "nsgo";
    private static final int REQUEST_TIMEOUT_MS = 10_000, ACK_TIMEOUT_MS = 4_000;
    private final Context context;
    private final int opcode;
    private final Bundle payload;
    private final BiConsumer<Bundle, String> callback;
    private final Handler handler = new Handler(Looper.getMainLooper(), this::reply);
    private final Runnable timeout = () -> fail("timeout", "NETWORK");
    private boolean finished;

    GmsRequest(Context context, int opcode, Bundle payload, BiConsumer<Bundle, String> callback) {
        this.context = context.getApplicationContext();
        this.opcode = opcode;
        this.payload = payload;
        this.callback = callback;
    }

    static Intent service() {
        return new Intent("com.google.android.c2dm.intent.REGISTER").setPackage(GmsPush.PACKAGE);
    }

    void start() {
        handler.postDelayed(timeout, opcode == SEND ? REQUEST_TIMEOUT_MS : ACK_TIMEOUT_MS);
        try {
            if (!context.bindService(service(), this, Context.BIND_AUTO_CREATE)) fail("bind refused", "INTERNAL_ERROR");
        } catch (SecurityException | IllegalStateException e) {
            fail("bind denied", "INTERNAL_ERROR");
        }
    }

    @Override public void onServiceConnected(ComponentName name, IBinder binder) {
        if (finished) return;
        try {
            if (!"android.os.IMessenger".equals(binder.getInterfaceDescriptor())) {
                fail("unexpected binder", "INTERNAL_ERROR");
                return;
            }
            Message request = Message.obtain();
            request.what = opcode;
            request.arg1 = 1; // Each request has its own reply messenger.
            request.replyTo = new Messenger(handler);
            Bundle data = request.getData();
            data.putString("pkg", context.getPackageName());
            data.putBoolean("oneWay", opcode != SEND);
            data.putBundle("data", payload);
            new Messenger(binder).send(request);
            Log.d(TAG, "gms push: sent IPC opcode " + opcode);
        } catch (RemoteException | SecurityException e) {
            fail("send failed", "INTERNAL_ERROR");
        }
    }

    @Override public void onServiceDisconnected(ComponentName name) { fail("disconnected", "NETWORK"); }
    @Override public void onBindingDied(ComponentName name) { fail("binding died", "NETWORK"); }
    @Override public void onNullBinding(ComponentName name) { fail("null binding", "INTERNAL_ERROR"); }

    private boolean reply(Message message) {
        if (finished) return true;
        Bundle reply = message.getData();
        Bundle result = opcode == SEND ? reply.getBundle("data") : reply;
        if (reply.getBoolean("unsupported") || result == null || (opcode != SEND && !reply.getBoolean("ack"))) {
            fail("unsupported or invalid reply", "INTERNAL_ERROR");
        } else {
            cancel();
            callback.accept(result, null);
        }
        return true;
    }

    private void fail(String stage, String reason) {
        if (finished) return;
        Log.w(TAG, "gms push: IPC opcode " + opcode + " " + stage);
        cancel();
        callback.accept(null, reason);
    }

    void cancel() {
        if (finished) return;
        finished = true;
        handler.removeCallbacks(timeout);
        try {
            context.unbindService(this);
        } catch (IllegalArgumentException notBound) {
            // A refused bind may not have registered the connection.
        }
    }
}
