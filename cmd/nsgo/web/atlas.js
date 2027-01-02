// Shared with the mini-program host. Each sprite occupies eleven little-endian
// float32s followed by one uint32 image index, as packed by
// internal/platform/canvas2d/atlas.go. The densities are the image's pixels a
// point across and down.
function drawAtlas(ctx, img, bytes, density, tints, densityY = density) {
  const sprites = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const alpha = ctx.globalAlpha;
  for (let i = 0; i < bytes.byteLength; i += 48) {
    const sx = sprites.getFloat32(i, true) * density, sy = sprites.getFloat32(i + 4, true) * densityY;
    const w = sprites.getFloat32(i + 8, true), h = sprites.getFloat32(i + 12, true);
    const a = sprites.getFloat32(i + 16, true), b = sprites.getFloat32(i + 20, true);
    const c = sprites.getFloat32(i + 24, true), d = sprites.getFloat32(i + 28, true);
    const x = sprites.getFloat32(i + 32, true), y = sprites.getFloat32(i + 36, true);
    const spriteAlpha = sprites.getFloat32(i + 40, true);
    const idx = sprites.getUint32(i + 44, true);
    const src = idx === 0 ? img : tints[idx - 1];
    ctx.globalAlpha = alpha * spriteAlpha;
    if (b === 0 && c === 0 && a > 0 && d > 0) {
      ctx.drawImage(src, sx, sy, w * density, h * densityY, x, y, w * a, h * d);
    } else {
      ctx.save();
      ctx.transform(a, b, c, d, x, y);
      ctx.drawImage(src, sx, sy, w * density, h * densityY, 0, 0, w, h);
      ctx.restore();
    }
  }
  ctx.globalAlpha = alpha;
}
