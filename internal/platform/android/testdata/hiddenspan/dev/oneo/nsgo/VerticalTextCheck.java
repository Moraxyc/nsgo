package dev.oneo.nsgo;

import android.content.Context;
import android.graphics.Canvas;
import java.io.BufferedInputStream;
import java.io.BufferedOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.util.ArrayList;
import java.util.List;

/** Exercises VerticalText measurement, column wrapping, truncation, hit testing, and drawing on the JVM. */
public final class VerticalTextCheck {
    public static void main(String[] args) throws IOException {
        if (!VerticalText.isUpright('月') || !VerticalText.isUpright('「')
                || !VerticalText.isUpright('（') || !VerticalText.isUpright('ー')) {
            throw new AssertionError("expected CJK and vertical punctuation upright");
        }
        if (VerticalText.isUpright('A') || VerticalText.isUpright('I') || VerticalText.isUpright('1')) {
            throw new AssertionError("expected Latin/digits rotated");
        }

        DataInputStream in = new DataInputStream(new BufferedInputStream(System.in));
        Context context = new Context();
        int cases = in.readInt();
        try (DataOutputStream out = new DataOutputStream(new BufferedOutputStream(System.out))) {
            for (int c = 0; c < cases; c++) {
                float density = 1f;
                float measureHeight = in.readFloat();
                float layoutHeight = in.readFloat();
                String text = Protocol.readString(in);
                Text.Style style = new Text.Style(in, density);
                int maxLines = in.readInt();
                List<Text.Span> spans = new ArrayList<>();
                for (int i = 0, n = in.readInt(); i < n; i++) spans.add(new Text.Span(in, density));
                List<Text.Attachment> attachments = new ArrayList<>();
                for (int i = 0, n = in.readInt(); i < n; i++) attachments.add(new Text.Attachment(in, density));
                int ellipsize = in.readUnsignedByte();
                Text.Shadow shadow = new Text.Shadow(in, density);
                style.readDecoration(in, density);
                for (Text.Span span : spans) span.style.readDecoration(in, density);
                for (Text.Span span : spans) span.hidden = Protocol.flag(in.readUnsignedByte(), 0);
                float indent = in.readFloat() * density;
                int lineBreak = in.readUnsignedByte();
                int writingMode = in.readUnsignedByte();
                in.readInt(); // surface ID

                Text.Prepared prepared = new Text.Prepared(
                        text, style, maxLines, ellipsize, shadow, spans, attachments, indent, lineBreak, writingMode);
                float[] size = prepared.measure(measureHeight);
                VerticalText.Layout layout = prepared.layoutVertical(layoutHeight);
                float[][] lines = layout.lines();
                TextNode node = new TextNode(context);
                node.setLayout(null, layout, 0, 0, prepared.clipLines(), shadow);
                Canvas canvas = new Canvas();
                node.onDraw(canvas);

                out.writeFloat(size[0]);
                out.writeFloat(size[1]);
                out.writeInt(lines.length);
                out.writeInt(layout.indexAt(size[0] - 4f, 4f, size[0]));
                out.writeInt(layout.indexAt(4f, 4f, size[0]));
                out.writeInt(canvas.ops.size());
                for (String op : canvas.ops) Protocol.writeString(out, op);
            }
            if (in.read() != -1) throw new IOException("unread fixture data");
        }
    }
}
