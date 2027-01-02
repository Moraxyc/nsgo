package dev.oneo.nsgo;

import android.graphics.Bitmap;
import android.graphics.Canvas;
import java.io.DataInputStream;

/** Plays a widget symbol's drawing at twice its size in two colors and prints its size, then a line for each color of the pixels ten points apart along its middle; then the characters of the names that follow. */
public final class WidgetSymbolCheck {
    public static void main(String[] args) throws Exception {
        DataInputStream in = new DataInputStream(System.in);
        byte[] data = new byte[in.readInt()];
        in.readFully(data);
        WidgetSymbol symbol = WidgetSymbol.read(data);
        System.out.println(symbol.width + "x" + symbol.height);
        int width = (int) symbol.width * 2, height = (int) symbol.height * 2;
        for (int color : new int[] {0xffff0000, 0xff00ff00}) {
            Bitmap bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888);
            Canvas canvas = new Canvas(bitmap);
            canvas.scale(2, 2);
            CanvasNode.play(canvas, symbol.width, symbol.height, symbol.ops, color);
            StringBuilder line = new StringBuilder();
            for (int x = 10; x < width; x += 20) line.append(String.format("%08x ", bitmap.image.getRGB(x, height / 2)));
            System.out.println(line.toString().trim());
        }
        data[0]++;
        if (WidgetSymbol.read(data) != null || WidgetSymbol.read(new byte[3]) != null) throw new AssertionError("read a drawing of another version");
        StringBuilder none = new StringBuilder();
        for (int n = in.readInt(); n > 0; n--) { String name = in.readUTF(); if (WidgetSymbol.glyph(name).isEmpty()) none.append(name).append(' '); }
        System.out.println("no character: " + none.toString().trim());
    }
}
