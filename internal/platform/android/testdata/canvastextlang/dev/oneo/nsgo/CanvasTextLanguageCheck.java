package dev.oneo.nsgo;

import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import java.io.ByteArrayInputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Locale;

public final class CanvasTextLanguageCheck {
    private static Text.Prepared readPrepared(byte[] payload) throws Exception {
        DataInputStream in = new DataInputStream(new ByteArrayInputStream(payload));
        String content = Protocol.readString(in);
        Text.Style style = new Text.Style(in, 1f);
        int maxLines = in.readInt();
        int ellipsize = in.readUnsignedByte();
        Text.Shadow shadow = new Text.Shadow(in, 1f);
        int spanCount = in.readInt();
        List<Text.Span> spans = new ArrayList<>(spanCount);
        for (int i = 0; i < spanCount; i++) spans.add(new Text.Span(in, 1f));
        int attCount = in.readInt();
        List<Text.Attachment> atts = new ArrayList<>(attCount);
        for (int i = 0; i < attCount; i++) atts.add(new Text.Attachment(in, 1f));
        style.readDecoration(in, 1f);
        for (int i = 0; i < spanCount; i++) spans.get(i).style.readDecoration(in, 1f);
        return new Text.Prepared(content, style, maxLines, ellipsize, shadow, spans, atts, 0f, 0);
    }

    private static int[] bandPixels(Bitmap bm, int x0, int y0, int x1, int y1) {
        int w = Math.max(0, x1 - x0), h = Math.max(0, y1 - y0);
        int[] out = new int[w * h];
        int k = 0;
        for (int y = y0; y < y1; y++) {
            for (int x = x0; x < x1; x++) {
                out[k++] = bm.getPixel(x, y);
            }
        }
        return out;
    }

    private static int[] inkRangeX(Bitmap bm, int x0, int y0, int x1, int y1) {
        int minX = Integer.MAX_VALUE, maxX = -1;
        for (int y = y0; y < y1; y++) {
            for (int x = x0; x < x1; x++) {
                int argb = bm.getPixel(x, y);
                int a = argb >>> 24;
                int r = (argb >> 16) & 0xff, g = (argb >> 8) & 0xff, b = argb & 0xff;
                // Ignore white background and green end-of-advance marker (0xff00aa44).
                if (a == 0 || (r > 245 && g > 245 && b > 245)) continue;
                if (g > r + 40 && g > b + 40) continue;
                minX = Math.min(minX, x);
                maxX = Math.max(maxX, x);
            }
        }
        return new int[] {minX, maxX};
    }

    public static void main(String[] args) throws Exception {
        // Set default locale to Simplified Chinese so an op without Font.Language
        // after a "ja" op must reset to "zh-CN" (Simplified Chinese glyphs), never "ja".
        Locale.setDefault(Locale.SIMPLIFIED_CHINESE);

        DataInputStream in = new DataInputStream(System.in);

        // Read Text.Prepared payloads for "ja" and "zh-Hans" to check MeasureText consistency.
        byte[] prepJaBytes = new byte[in.readInt()];
        in.readFully(prepJaBytes);
        byte[] prepZhBytes = new byte[in.readInt()];
        in.readFully(prepZhBytes);
        byte[] prepKoBytes = new byte[in.readInt()];
        in.readFully(prepKoBytes);

        Text.Prepared prepJa = readPrepared(prepJaBytes);
        Text.Prepared prepZh = readPrepared(prepZhBytes);
        float measuredJa = prepJa.measure(Float.NaN)[0];
        float measuredZh = prepZh.measure(Float.NaN)[0];

        DataInputStream koStyleIn = new DataInputStream(new ByteArrayInputStream(prepKoBytes));
        Protocol.readString(koStyleIn); // content
        Text.Style koStyle = new Text.Style(koStyleIn, 1f);

        // 1. Combined drawing: "ja", "" (empty reset after "ja"), "zh-Hans" in one drawing.
        int combinedW = in.readInt(), combinedH = in.readInt();
        byte[] combinedOps = new byte[in.readInt()];
        in.readFully(combinedOps);

        Bitmap combinedBm = Bitmap.createBitmap(combinedW, combinedH, Bitmap.Config.ARGB_8888);
        combinedBm.eraseColor(Color.WHITE);
        Canvas combinedCanvas = new Canvas(combinedBm);
        CanvasNode.play(combinedCanvas, combinedW, combinedH, combinedOps);

        // Combined drawing has 1 background FillRect ("path"), 3 FillText ("text"), and 2 marker FillRect ("path").
        List<Canvas.RecordedDraw> textDraws = new ArrayList<>();
        for (Canvas.RecordedDraw rd : combinedCanvas.draws) {
            if ("text".equals(rd.kind)) textDraws.add(rd);
        }
        if (textDraws.size() != 3) {
            throw new AssertionError("combined text draws = " + textDraws.size() + ", want 3");
        }
        if (!"ja".equals(textDraws.get(0).localeTag)) {
            throw new AssertionError("op 0 locale = " + textDraws.get(0).localeTag + ", want ja");
        }
        if (!"default".equals(textDraws.get(1).localeTag)) {
            throw new AssertionError("op 1 (empty language after ja) locale = " + textDraws.get(1).localeTag
                    + ", want the user's locale list");
        }
        if (!"zh-Hans".equals(textDraws.get(2).localeTag)) {
            throw new AssertionError("op 2 locale = " + textDraws.get(2).localeTag + ", want zh-Hans");
        }

        boolean distinctCJK = Paint.hasDistinctJaAndZhHans();
        if (distinctCJK) {
            int[] bandJa = bandPixels(combinedBm, 8, 8, 120, 56);
            int[] bandReset = bandPixels(combinedBm, 8, 68, 120, 116);
            int[] bandZh = bandPixels(combinedBm, 8, 128, 120, 176);
            if (Arrays.equals(bandJa, bandZh)) {
                throw new AssertionError("combined drawing: ja and zh-Hans rendered identical pixels");
            }
            if (!Arrays.equals(bandReset, bandZh) || Arrays.equals(bandReset, bandJa)) {
                throw new AssertionError("combined drawing: empty-language op after ja kept ja glyph pixels instead of default locale");
            }

            int[] inkJa = inkRangeX(combinedBm, 8, 8, 160, 56);
            int[] inkZh = inkRangeX(combinedBm, 8, 128, 160, 176);
            if (inkJa[1] < inkJa[0] || inkZh[1] < inkZh[0]) {
                throw new AssertionError("combined drawing: missing rendered ink");
            }
            // Ink starts near x=10, reaches into the third character, and fits within x=10 + MeasureText.
            if (inkJa[0] < 8 || inkJa[0] > 18 || inkJa[1] - inkJa[0] < measuredJa * 0.65f || inkJa[1] > 10 + Math.ceil(measuredJa) + 2) {
                throw new AssertionError("ja ink [" + inkJa[0] + ".." + inkJa[1] + "] disagrees with MeasureText " + measuredJa);
            }
            if (inkZh[0] < 8 || inkZh[0] > 18 || inkZh[1] - inkZh[0] < measuredZh * 0.65f || inkZh[1] > 10 + Math.ceil(measuredZh) + 2) {
                throw new AssertionError("zh-Hans ink [" + inkZh[0] + ".." + inkZh[1] + "] disagrees with MeasureText " + measuredZh);
            }
        }

        // Verify CanvasNode's Paint.measureText matches Text.Prepared.measure (MeasureText) for both locales.
        Paint pJa = new Paint();
        pJa.setTextSize(36f);
        pJa.setTextLocale(Text.textLocale("ja"));
        Paint pZh = new Paint();
        pZh.setTextSize(36f);
        pZh.setTextLocale(Text.textLocale("zh-Hans"));
        if (Math.ceil(pJa.measureText("骨直。")) != measuredJa) {
            throw new AssertionError("Canvas Paint.measureText(ja) = " + pJa.measureText("骨直。") + " vs Text.Prepared " + measuredJa);
        }
        if (Math.ceil(pZh.measureText("骨直。")) != measuredZh) {
            throw new AssertionError("Canvas Paint.measureText(zh-Hans) = " + pZh.measureText("骨直。") + " vs Text.Prepared " + measuredZh);
        }

        // 2. Per-mode drawings: each has 3 text ops ("ja", "" reset, "zh-Hans").
        int modeCount = in.readInt();
        for (int m = 0; m < modeCount; m++) {
            String mode = Protocol.readString(in);
            boolean expectStroke = in.readUnsignedByte() != 0;
            boolean expectGrad = in.readUnsignedByte() != 0;
            boolean expectShadow = in.readUnsignedByte() != 0;
            boolean expectOutline = in.readUnsignedByte() != 0;
            boolean expectEmoji = in.readUnsignedByte() != 0;
            byte[] ops = new byte[in.readInt()];
            in.readFully(ops);

            Bitmap bm = Bitmap.createBitmap(220, 200, Bitmap.Config.ARGB_8888);
            bm.eraseColor(Color.WHITE);
            Canvas c = new Canvas(bm);
            CanvasNode.play(c, 220, 200, ops);

            // Beside emoji, each op draws its letters' outline and then its emoji, the only one sheared.
            int per = expectEmoji ? 2 : 1;
            if (c.draws.size() != 3 * per) {
                throw new AssertionError(mode + ": draw count = " + c.draws.size() + ", want " + 3 * per);
            }
            String[] wantTags = {"ja", "default", "zh-Hans"};
            for (int i = 0; i < c.draws.size(); i++) {
                Canvas.RecordedDraw d = c.draws.get(i);
                boolean emoji = i % per == 1;
                String wantKind = expectOutline && !emoji ? "path" : "text";
                if (!wantKind.equals(d.kind)) {
                    throw new AssertionError(mode + " draw " + i + ": kind = " + d.kind + ", want " + wantKind);
                }
                if (!wantTags[i / per].equals(d.localeTag)) {
                    throw new AssertionError(mode + " draw " + i + ": locale = " + d.localeTag + ", want " + wantTags[i / per]);
                }
                if (d.stroked != expectStroke || d.gradient != expectGrad
                        || d.shadowed != expectShadow || d.sheared != emoji) {
                    throw new AssertionError(mode + " draw " + i + ": flags stroke=" + d.stroked
                            + " grad=" + d.gradient + " shadow=" + d.shadowed + " shear=" + d.sheared);
                }
            }
            if (distinctCJK) {
                int[] bJa = bandPixels(bm, 6, 8, 175, 58);
                int[] bReset = bandPixels(bm, 6, 68, 175, 118);
                int[] bZh = bandPixels(bm, 6, 128, 175, 178);
                if (Arrays.equals(bJa, bZh)) {
                    throw new AssertionError(mode + ": ja and zh-Hans rendered identical pixels");
                }
                if (!Arrays.equals(bReset, bZh) || Arrays.equals(bReset, bJa)) {
                    throw new AssertionError(mode + ": empty-language op after ja did not reset to default locale pixels");
                }
            }
        }

        // 3. Korean keep-all locale parity with Text.Style.
        byte[] koOps = new byte[in.readInt()];
        in.readFully(koOps);
        Canvas koCanvas = new Canvas(Bitmap.createBitmap(200, 80, Bitmap.Config.ARGB_8888));
        CanvasNode.play(koCanvas, 200, 80, koOps);
        if (koCanvas.draws.size() != 1 || !koStyle.locale.toLanguageTag().equals(koCanvas.draws.get(0).localeTag)) {
            throw new AssertionError("Korean canvas locale = "
                    + (koCanvas.draws.isEmpty() ? "none" : koCanvas.draws.get(0).localeTag)
                    + ", want " + koStyle.locale.toLanguageTag());
        }

        // 4. CanvasSplit analyzes and splits animated drawings containing Font.Language text ops.
        byte[] splitOps = new byte[in.readInt()];
        in.readFully(splitOps);
        int animOffset = in.readInt();
        CanvasSplit.Analysis analysis = CanvasSplit.analyze(splitOps, new int[] {animOffset});
        if (!analysis.splits() || analysis.needsLayer) {
            throw new AssertionError("CanvasSplit failed on Font.Language drawing: split="
                    + analysis.split + " needsLayer=" + analysis.needsLayer);
        }

        DataOutputStream out = new DataOutputStream(System.out);
        out.writeByte(distinctCJK ? 1 : 0);
        out.flush();
    }
}
