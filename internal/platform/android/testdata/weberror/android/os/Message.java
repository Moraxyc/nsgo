package android.os;

public class Message {
    public Object obj;
    public int sent;

    public void sendToTarget() {
        sent++;
    }
}
