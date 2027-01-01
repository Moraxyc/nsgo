package dev.oneo.nsgo;

import android.content.Context;
import android.view.ViewGroup;
import java.io.BufferedInputStream;
import java.io.BufferedOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Locale;

/** Feeds the Android runtime's Selection the same boxes and gestures as the Go driver. */
public final class SelectionCheck {
    public static void main(String[] args) throws IOException {
        Locale.setDefault(Locale.ROOT);
        DataInputStream in = new DataInputStream(new BufferedInputStream(System.in));
        Context context = new Context();
        int hostX = (int) in.readFloat(), hostY = (int) in.readFloat();
        int areaX = (int) in.readFloat(), areaY = (int) in.readFloat();
        ViewGroup host = new ViewGroup(context, hostX, hostY);
        ViewGroup area = new ViewGroup(context, hostX + areaX, hostY + areaY);
        TextNode[] texts = new TextNode[in.readInt()];
        int[] textX = new int[texts.length], textY = new int[texts.length];
        for (int i = 0; i < texts.length; i++) {
            String text = Protocol.readString(in);
            int x = (int) in.readFloat(), y = (int) in.readFloat();
            int width = (int) in.readFloat(), height = (int) in.readFloat();
            textX[i] = x;
            textY[i] = y;
            texts[i] = new TextNode(context, text, hostX + areaX + x, hostY + areaY + y, width, height);
            area.addView(texts[i]);
        }
        List<Selection.Report> reports = new ArrayList<>();
        WindowPlaces places = new WindowPlaces(host);
        Selection selection = new Selection(host, area, reports::add, places, new TextMagnifier(host));
        try (DataOutputStream out = new DataOutputStream(new BufferedOutputStream(System.out))) {
            int steps = in.readInt();
            for (int i = 0; i < steps; i++) {
                reports.clear();
                int op = in.readUnsignedByte();
                float x = in.readFloat(), y = in.readFloat();
                switch (op) {
                    case 0: selection.selectWordAt(areaX + x, areaY + y); break;
                    case 1: selection.beginDrag(0); selection.drag(areaX + x, areaY + y); break;
                    case 2: selection.beginDrag(1); selection.drag(areaX + x, areaY + y); break;
                    case 3: selection.selectAll(); break;
                    case 4: selection.clear(); break;
                    case 5: {
                        // Outer scroll: area and every text move together in the window.
                        areaX += (int) x;
                        areaY += (int) y;
                        area.setLocation(hostX + areaX, hostY + areaY);
                        for (int j = 0; j < texts.length; j++) {
                            texts[j].setLocation(hostX + areaX + textX[j], hostY + areaY + textY[j]);
                        }
                        if (!selection.refresh()) selection.clear();
                        break;
                    }
                    case 6: {
                        // Inner layout/scroll shift: texts move relative to the area.
                        for (int j = 0; j < texts.length; j++) {
                            textX[j] += (int) x;
                            textY[j] += (int) y;
                            texts[j].setLocation(hostX + areaX + textX[j], hostY + areaY + textY[j]);
                        }
                        if (!selection.refresh()) selection.clear();
                        break;
                    }
                    case 7: {
                        // Detach the area and refresh, as NsgoView.refreshSelection does.
                        area.setAttached(false);
                        if (!selection.refresh()) selection.clear();
                        break;
                    }
                    case 8:
                        places.scale = x;
                        break;
                    default: throw new IOException("unknown selection step " + op);
                }
                out.writeBoolean(selection.isEmpty());
                Protocol.writeString(out, selection.text());
                for (TextNode text : texts) {
                    out.writeInt(text.from);
                    out.writeInt(text.to);
                }
                out.writeInt(reports.size());
                for (Selection.Report r : reports) {
                    Protocol.writeString(out, r.text);
                    out.writeInt(r.x);
                    out.writeInt(r.y);
                    out.writeInt(r.width);
                    out.writeInt(r.height);
                    // The texts' IDs are their places from 1.
                    Protocol.writeString(out, r.detail(1, text -> Arrays.asList(texts).indexOf(text) + 1));
                }
            }
            if (in.read() != -1) throw new IOException("unread selection fixture data");
        }
    }
}
