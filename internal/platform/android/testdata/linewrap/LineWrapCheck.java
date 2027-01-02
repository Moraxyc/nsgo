package dev.oneo.nsgo;

import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.text.BreakIterator;
import java.util.List;

/** Wraps the texts linewrap_test.go sends and answers their lines. */
public final class LineWrapCheck {
    public static void main(String[] args) throws Exception {
        DataInputStream in = new DataInputStream(System.in);
        DataOutputStream out = new DataOutputStream(System.out);
        BreakIterator chars = BreakIterator.getCharacterInstance();
        String joined = "\uD83D\uDC68\u200D\uD83D\uDC69";
        chars.setText(joined);
        out.writeBoolean(chars.next() == joined.length());
        for (int n = in.readInt(); n > 0; n--) {
            String text = Protocol.readString(in);
            boolean anywhere = in.readBoolean();
            float limit = in.readFloat(), indent = in.readFloat(), tab = in.readFloat();
            float[] advances = new float[text.length()];
            for (int i = 0; i < advances.length; i++) advances[i] = in.readFloat();
            LineWrap.spread(text, advances);
            List<LineWrap.Line> lines = LineWrap.wrap(text, anywhere, advances, limit, indent, tab);
            out.writeInt(lines.size());
            for (LineWrap.Line line : lines) {
                out.writeInt(line.start);
                out.writeInt(line.content);
                out.writeInt(line.end);
                out.writeBoolean(line.soft);
            }
        }
        out.flush();
    }
}
