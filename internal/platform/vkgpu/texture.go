package vkgpu

import (
	"fmt"
	"runtime"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type vkTexture struct {
	image     uint64
	mem       uint64
	view      uint64
	format    driver.GPUTextureFormat
	vkFormat  uint32
	dimension driver.GPUTextureDimension
	width     uint32
	height    uint32
	depth     uint32
	layers    uint32
	mipLevels uint32
	layout    uint32
	// storageViews holds the single-level, single-layer views storage bindings made, keyed by mip level << 32 | array layer.
	storageViews map[uint64]uint64
}

func vkTextureFormat(f driver.GPUTextureFormat) (uint32, bool) {
	switch f {
	case driver.GPUFormatRGBA8Unorm:
		return vkFormatR8G8B8A8Unorm, true
	case driver.GPUFormatRGBA8UnormSRGB:
		return vkFormatR8G8B8A8Srgb, true
	case driver.GPUFormatBGRA8Unorm:
		return vkFormatB8G8R8A8Unorm, true
	case driver.GPUFormatBGRA8UnormSRGB:
		return vkFormatB8G8R8A8Srgb, true
	case driver.GPUFormatRG8Unorm:
		return vkFormatR8G8Unorm, true
	case driver.GPUFormatR8Unorm:
		return vkFormatR8Unorm, true
	case driver.GPUFormatRGBA16Float:
		return vkFormatR16G16B16A16Sfloat, true
	case driver.GPUFormatR16Unorm:
		return vkFormatR16Unorm, true
	case driver.GPUFormatRG16Unorm:
		return vkFormatR16G16Unorm, true
	case driver.GPUFormatRGBA16Unorm:
		return vkFormatR16G16B16A16Unorm, true
	case driver.GPUFormatR16Float:
		return vkFormatR16Sfloat, true
	case driver.GPUFormatRG16Float:
		return vkFormatR16G16Sfloat, true
	case driver.GPUFormatRGBA32Float:
		return vkFormatR32G32B32A32Sfloat, true
	case driver.GPUFormatR32Float:
		return vkFormatR32Sfloat, true
	case driver.GPUFormatRG11B10Float:
		return vkFormatB10G11R11UfloatPack32, true
	case driver.GPUFormatRGB10A2Unorm:
		return vkFormatA2B10G10R10UnormPack32, true
	case driver.GPUFormatBC1RGBAUnorm:
		return vkFormatBC1RGBAUnormBlock, true
	case driver.GPUFormatBC1RGBAUnormSRGB:
		return vkFormatBC1RGBASrgbBlock, true
	case driver.GPUFormatBC3RGBAUnorm:
		return vkFormatBC3UnormBlock, true
	case driver.GPUFormatBC3RGBAUnormSRGB:
		return vkFormatBC3SrgbBlock, true
	case driver.GPUFormatBC4RUnorm:
		return vkFormatBC4UnormBlock, true
	case driver.GPUFormatBC5RGUnorm:
		return vkFormatBC5UnormBlock, true
	case driver.GPUFormatBC6HRGBUfloat:
		return vkFormatBC6HUfloatBlock, true
	case driver.GPUFormatBC6HRGBFloat:
		return vkFormatBC6HSfloatBlock, true
	case driver.GPUFormatBC7RGBAUnorm:
		return vkFormatBC7UnormBlock, true
	case driver.GPUFormatBC7RGBAUnormSRGB:
		return vkFormatBC7SrgbBlock, true
	case driver.GPUFormatETC2RGB8Unorm:
		return vkFormatETC2R8G8B8UnormBlock, true
	case driver.GPUFormatETC2RGB8UnormSRGB:
		return vkFormatETC2R8G8B8SrgbBlock, true
	case driver.GPUFormatETC2RGBA8Unorm:
		return vkFormatETC2R8G8B8A8UnormBlock, true
	case driver.GPUFormatETC2RGBA8UnormSRGB:
		return vkFormatETC2R8G8B8A8SrgbBlock, true
	case driver.GPUFormatEACR11Unorm:
		return vkFormatEACR11UnormBlock, true
	case driver.GPUFormatEACRG11Unorm:
		return vkFormatEACR11G11UnormBlock, true
	case driver.GPUFormatASTC4x4Unorm:
		return vkFormatASTC4x4UnormBlock, true
	case driver.GPUFormatASTC4x4UnormSRGB:
		return vkFormatASTC4x4SrgbBlock, true
	default:
		return 0, false
	}
}

// formatUsages is what a device does with the 16-bit formats, whose normalized ones Vulkan leaves optional, by the optimal-tiling format features formatFeatures reports. This device runs no render passes, so it draws to none of them.
func formatUsages(formatFeatures func(vkFormat uint32) uint32) map[driver.GPUTextureFormat]driver.GPUFormatUsage {
	const need = vkFormatFeatureSampledImageBit | vkFormatFeatureTransferSrcBit | vkFormatFeatureTransferDstBit
	usages := map[driver.GPUTextureFormat]driver.GPUFormatUsage{}
	for _, f := range driver.GPU16BitFormats() {
		vkFmt, _ := vkTextureFormat(f)
		have := formatFeatures(vkFmt)
		if have&need != need {
			continue
		}
		usages[f] = driver.GPUFormatSampled
		if have&vkFormatFeatureFilterLinearBit != 0 {
			usages[f] |= driver.GPUFormatFilterable
		}
	}
	return usages
}

// compressedFormatSupport returns the texture compression flags and formats of a device with the features feats enabled, whose optimal-tiling format features formatFeatures reports. A format counts when its family's feature is enabled and the device samples it and copies it both ways, as every texture here is a transfer source and destination; a family's flag is set when any of its formats counts.
func compressedFormatSupport(feats vkPhysicalDeviceFeatures, formatFeatures func(vkFormat uint32) uint32) driver.GPUFeatures {
	family := driver.GPUFeatures{
		TextureCompressionBC:   feats.flags[vkFeatureTextureCompressionBC] != 0,
		TextureCompressionETC2: feats.flags[vkFeatureTextureCompressionETC2] != 0,
		TextureCompressionASTC: feats.flags[vkFeatureTextureCompressionASTCLDR] != 0,
	}
	all := driver.GPUFeatures{TextureCompressionBC: true, TextureCompressionETC2: true, TextureCompressionASTC: true}
	const need = vkFormatFeatureSampledImageBit | vkFormatFeatureTransferSrcBit | vkFormatFeatureTransferDstBit
	var out driver.GPUFeatures
	for _, f := range all.SupportedCompressedFormats() {
		vkFmt, ok := vkTextureFormat(f)
		if !ok || !family.SupportsCompressedFormat(f) || formatFeatures(vkFmt)&need != need {
			continue
		}
		out.CompressedFormats = append(out.CompressedFormats, f)
		switch {
		case (driver.GPUFeatures{TextureCompressionBC: true}).SupportsCompressedFormat(f):
			out.TextureCompressionBC = true
		case (driver.GPUFeatures{TextureCompressionETC2: true}).SupportsCompressedFormat(f):
			out.TextureCompressionETC2 = true
		default:
			out.TextureCompressionASTC = true
		}
	}
	return out
}

func (h *Headless) destroyTextureImmediate(t *vkTexture) {
	if t == nil {
		return
	}
	for k, v := range t.storageViews {
		vkCall(h.fn.destroyImageView, h.device, uintptr(v), 0)
		delete(t.storageViews, k)
	}
	if t.view != 0 && h.fn.destroyImageView != 0 {
		vkCall(h.fn.destroyImageView, h.device, uintptr(t.view), 0)
		t.view = 0
	}
	if t.image != 0 && h.fn.destroyImage != 0 {
		vkCall(h.fn.destroyImage, h.device, uintptr(t.image), 0)
		t.image = 0
	}
	if t.mem != 0 && h.fn.freeMemory != 0 {
		vkCall(h.fn.freeMemory, h.device, uintptr(t.mem), 0)
		t.mem = 0
	}
}

func (h *Headless) createTexture(fc *frameCtx, id driver.GPUID, desc *driver.GPUTextureDesc) {
	if desc == nil {
		h.fail(driver.GPUErrorInvalidDescriptor, "CreateTexture %d: nil descriptor", id)
		return
	}
	if old := h.textures[id]; old != nil {
		h.deferDestroy(func() { h.destroyTextureImmediate(old) })
		delete(h.textures, id)
	}
	vkFmt, ok := vkTextureFormat(desc.Format)
	if !ok {
		h.fail(driver.GPUErrorUnsupported, "CreateTexture %d: unsupported Vulkan compute texture format %s", id, desc.Format)
		return
	}
	mipLevels := max(desc.MipLevels, 1)
	layers := max(desc.Layers, 1)
	depth := max(desc.Depth, 1)
	imgType := uint32(vkImageType2D)
	viewType := uint32(vkImageViewType2D)
	flags := uint32(0)
	switch desc.Dimension {
	case driver.GPUDimCube:
		flags = vkImageCreateCubeCompatibleBit
		if layers < 6 {
			layers = 6
		}
		viewType = vkImageViewTypeCube
		depth = 1
	case driver.GPUDim2DArray:
		viewType = vkImageViewType2DArray
		depth = 1
	case driver.GPUDim3D:
		imgType = vkImageType3D
		viewType = vkImageViewType3D
		layers = 1
	default:
		depth = 1
		layers = 1
	}

	usage := uint32(vkImageUsageTransferSrcBit | vkImageUsageTransferDstBit)
	if desc.Usage&driver.GPUTextureSampled != 0 {
		usage |= vkImageUsageSampledBit
	}
	if desc.Usage&driver.GPUTextureStorage != 0 {
		usage |= vkImageUsageStorageBit
	}
	// Ensure at least sampled so the image is valid even if only CopySrc/CopyDst was requested.
	if usage == (vkImageUsageTransferSrcBit | vkImageUsageTransferDstBit) {
		usage |= vkImageUsageSampledBit
	}

	ici := vkImageCreateInfo{
		sType:         vkStructImageCreateInfo,
		flags:         flags,
		imageType:     imgType,
		format:        vkFmt,
		extent:        vkExtent3D{width: max(desc.Width, 1), height: max(desc.Height, 1), depth: depth},
		mipLevels:     mipLevels,
		arrayLayers:   layers,
		samples:       vkSampleCount1Bit,
		tiling:        vkImageTilingOptimal,
		usage:         usage,
		sharingMode:   vkSharingModeExclusive,
		initialLayout: vkImageLayoutUndefined,
	}
	var img uint64
	r := int32(vkCall(h.fn.createImage, h.device, uintptr(unsafe.Pointer(&ici)), 0, uintptr(unsafe.Pointer(&img))))
	runtime.KeepAlive(&ici)
	if r != vkSuccess || img == 0 {
		h.fail(driver.GPUErrorOutOfMemory, "vkCreateImage(%d) failed (VkResult %d)", id, r)
		return
	}

	var req vkMemoryRequirements
	vkCall(h.fn.getImgMemReq, h.device, uintptr(img), uintptr(unsafe.Pointer(&req)))
	memIdx, found := h.findMemoryType(req.memoryTypeBits, vkMemDeviceLocalBit, vkMemDeviceLocalBit, vkMemHostVisibleBit)
	if !found {
		memIdx, found = h.findMemoryType(req.memoryTypeBits, 0, 0, 0)
	}
	if !found {
		vkCall(h.fn.destroyImage, h.device, uintptr(img), 0)
		h.fail(driver.GPUErrorOutOfMemory, "CreateTexture %d: no matching memory type", id)
		return
	}
	mai := vkMemoryAllocateInfo{
		sType:           vkStructMemoryAllocateInfo,
		allocationSize:  req.size,
		memoryTypeIndex: memIdx,
	}
	var mem uint64
	r = int32(vkCall(h.fn.allocMemory, h.device, uintptr(unsafe.Pointer(&mai)), 0, uintptr(unsafe.Pointer(&mem))))
	runtime.KeepAlive(&mai)
	if r != vkSuccess || mem == 0 {
		vkCall(h.fn.destroyImage, h.device, uintptr(img), 0)
		h.fail(driver.GPUErrorOutOfMemory, "CreateTexture %d: vkAllocateMemory failed (VkResult %d)", id, r)
		return
	}
	r = int32(vkCall(h.fn.bindImageMem, h.device, uintptr(img), uintptr(mem), 0))
	if r != vkSuccess {
		vkCall(h.fn.freeMemory, h.device, uintptr(mem), 0)
		vkCall(h.fn.destroyImage, h.device, uintptr(img), 0)
		h.fail(driver.GPUErrorFailed, "CreateTexture %d: vkBindImageMemory failed (VkResult %d)", id, r)
		return
	}

	vci := vkImageViewCreateInfo{
		sType:    vkStructImageViewCreateInfo,
		image:    img,
		viewType: viewType,
		format:   vkFmt,
		subresourceRange: vkImageSubresourceRange{
			aspectMask:     vkImageAspectColorBit,
			baseMipLevel:   0,
			levelCount:     mipLevels,
			baseArrayLayer: 0,
			layerCount:     layers,
		},
	}
	var view uint64
	r = int32(vkCall(h.fn.createImageView, h.device, uintptr(unsafe.Pointer(&vci)), 0, uintptr(unsafe.Pointer(&view))))
	runtime.KeepAlive(&vci)
	if r != vkSuccess || view == 0 {
		vkCall(h.fn.freeMemory, h.device, uintptr(mem), 0)
		vkCall(h.fn.destroyImage, h.device, uintptr(img), 0)
		h.fail(driver.GPUErrorFailed, "CreateTexture %d: vkCreateImageView failed (VkResult %d)", id, r)
		return
	}

	tex := &vkTexture{
		image:     img,
		mem:       mem,
		view:      view,
		format:    desc.Format,
		vkFormat:  vkFmt,
		dimension: desc.Dimension,
		width:     max(desc.Width, 1),
		height:    max(desc.Height, 1),
		depth:     depth,
		layers:    layers,
		mipLevels: mipLevels,
		layout:    vkImageLayoutUndefined,
	}
	h.textures[id] = tex

	// Transition immediately to GENERAL so storage and sampled reads/writes work uniformly.
	if cmd, err := fc.ensureCmd(); err == nil {
		h.transitionImage(cmd, tex, vkImageLayoutGeneral)
	}
}

// storageView returns the image view a storage binding of mip level mip and array layer layer reads and writes: the texture's own view for a single-level 2D or 3D image, else a 2D (or, for a volume, 3D) view of that one level and layer, which lives as long as the texture.
func (h *Headless) storageView(t *vkTexture, mip, layer uint32) (uint64, error) {
	is3D := t.dimension == driver.GPUDim3D
	if t.mipLevels == 1 && (is3D || t.dimension == driver.GPUDim2D) {
		return t.view, nil
	}
	if mip >= t.mipLevels || layer >= t.layers {
		return 0, fmt.Errorf("storage view mip %d, layer %d is outside a texture of %d mips and %d layers", mip, layer, t.mipLevels, t.layers)
	}
	key := uint64(mip)<<32 | uint64(layer)
	if v, ok := t.storageViews[key]; ok {
		return v, nil
	}
	viewType := uint32(vkImageViewType2D)
	if is3D {
		viewType = vkImageViewType3D
	}
	vci := vkImageViewCreateInfo{
		sType:    vkStructImageViewCreateInfo,
		image:    t.image,
		viewType: viewType,
		format:   t.vkFormat,
		subresourceRange: vkImageSubresourceRange{
			aspectMask:     vkImageAspectColorBit,
			baseMipLevel:   mip,
			levelCount:     1,
			baseArrayLayer: layer,
			layerCount:     1,
		},
	}
	var view uint64
	r := int32(vkCall(h.fn.createImageView, h.device, uintptr(unsafe.Pointer(&vci)), 0, uintptr(unsafe.Pointer(&view))))
	runtime.KeepAlive(&vci)
	if r != vkSuccess || view == 0 {
		return 0, fmt.Errorf("vkCreateImageView for storage mip %d, layer %d failed (VkResult %d)", mip, layer, r)
	}
	if t.storageViews == nil {
		t.storageViews = map[uint64]uint64{}
	}
	t.storageViews[key] = view
	return view, nil
}

func (h *Headless) transitionImage(cmd uintptr, t *vkTexture, newLayout uint32) {
	if t == nil || t.layout == newLayout {
		return
	}
	bar := vkImageMemoryBarrier{
		sType:               vkStructImageMemoryBarrier,
		srcAccessMask:       vkAccessMemoryWriteBit | vkAccessShaderWriteBit | vkAccessTransferWriteBit,
		dstAccessMask:       vkAccessMemoryReadBit | vkAccessMemoryWriteBit | vkAccessShaderReadBit | vkAccessShaderWriteBit | vkAccessTransferReadBit | vkAccessTransferWriteBit,
		oldLayout:           t.layout,
		newLayout:           newLayout,
		srcQueueFamilyIndex: vkQueueFamilyIgnored,
		dstQueueFamilyIndex: vkQueueFamilyIgnored,
		image:               t.image,
		subresourceRange: vkImageSubresourceRange{
			aspectMask:     vkImageAspectColorBit,
			baseMipLevel:   0,
			levelCount:     t.mipLevels,
			baseArrayLayer: 0,
			layerCount:     t.layers,
		},
	}
	vkCall(h.fn.cmdPipelineBar, cmd,
		vkStageAllCommandsBit, vkStageAllCommandsBit,
		0, 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&bar)),
	)
	runtime.KeepAlive(&bar)
	t.layout = newLayout
}

func (h *Headless) writeTexture(fc *frameCtx, op *driver.GPUResourceOp) {
	tex := h.textures[op.ID]
	if tex == nil {
		h.fail(driver.GPUErrorInvalidDescriptor, "WriteTexture: texture %d does not exist", op.ID)
		return
	}
	if len(op.Data) == 0 {
		return
	}
	// Rows, row pitches and RowsPerImage count blocks: one texel for uncompressed formats, 4x4 texels for compressed ones.
	bw, bh := tex.format.BlockSize()
	bpb := tex.format.BytesPerBlock()
	if bw == 0 || bh == 0 || bpb == 0 {
		h.fail(driver.GPUErrorUnsupported, "WriteTexture: unsupported format %s", tex.format)
		return
	}
	mipW, mipH, mipD := driver.GPUMipSize3D(tex.width, tex.height, tex.depth, op.TextureDst.MipLevel)
	w := mipW - min(op.TextureDst.OriginX, mipW)
	if op.DataLayout.BytesPerRow > 0 {
		if rowTexels := op.DataLayout.BytesPerRow / bpb * bw; rowTexels > 0 && rowTexels < w {
			w = rowTexels
		}
	}
	rowPitch := op.DataLayout.BytesPerRow
	if rowPitch == 0 {
		rowPitch = (w + bw - 1) / bw * bpb
	}
	blockRowsAvail := uint32(len(op.Data)) / max(rowPitch, 1)
	rows := min(blockRowsAvail*bh, mipH-min(op.TextureDst.OriginY, mipH))
	slices := uint32(1)
	if tex.dimension == driver.GPUDim3D {
		rowsPerImg := op.DataLayout.RowsPerImage
		if rowsPerImg == 0 {
			rowsPerImg = (mipH + bh - 1) / bh
		}
		if rowsPerImg > 0 && rowPitch > 0 {
			slices = max(uint32(len(op.Data))/max(rowsPerImg*rowPitch, 1), 1)
			slices = min(slices, mipD-min(op.TextureDst.OriginZ, mipD))
		}
	}
	if w == 0 || rows == 0 {
		return
	}
	cmd, err := fc.ensureCmd()
	if err != nil {
		h.fail(driver.GPUErrorFailed, "WriteTexture: %v", err)
		return
	}
	st, off, err := h.allocStaging(fc.slot, uint64(len(op.Data)), false, false)
	if err != nil {
		h.fail(driver.GPUErrorOutOfMemory, "WriteTexture staging: %v", err)
		return
	}
	copy(unsafe.Slice((*byte)(unsafe.Add(st.ptr, off)), len(op.Data)), op.Data)
	h.transitionImage(cmd, tex, vkImageLayoutTransferDstOptimal)
	region := vkBufferImageCopy{
		bufferOffset:      off,
		bufferRowLength:   rowPitch / bpb * bw,
		bufferImageHeight: op.DataLayout.RowsPerImage * bh,
		imageSubresource: vkImageSubresourceLayers{
			aspectMask:     vkImageAspectColorBit,
			mipLevel:       op.TextureDst.MipLevel,
			baseArrayLayer: op.TextureDst.ArrayLayer,
			layerCount:     1,
		},
		imageOffset: vkOffset3D{x: int32(op.TextureDst.OriginX), y: int32(op.TextureDst.OriginY), z: int32(op.TextureDst.OriginZ)},
		imageExtent: vkExtent3D{width: w, height: rows, depth: slices},
	}
	vkCall(h.fn.cmdCopyBufToImg, cmd, uintptr(st.handle), uintptr(tex.image), vkImageLayoutTransferDstOptimal, 1, uintptr(unsafe.Pointer(&region)))
	runtime.KeepAlive(&region)
	h.transitionImage(cmd, tex, vkImageLayoutGeneral)
	fc.markTransferWrite()
}

// copyImages are the subresource, offset and extent of a copy of layers images of t from c on. Vulkan counts a 3D image's slices in the extent's depth, beside one layer.
func (t *vkTexture) copyImages(c driver.GPUTextureCopy, layers uint32) (sub vkImageSubresourceLayers, offset vkOffset3D, depth uint32) {
	sub = vkImageSubresourceLayers{aspectMask: vkImageAspectColorBit, mipLevel: c.MipLevel, baseArrayLayer: c.ArrayLayer, layerCount: max(layers, 1)}
	offset = vkOffset3D{x: int32(c.OriginX), y: int32(c.OriginY)}
	depth = 1
	if t.dimension == driver.GPUDim3D {
		depth = sub.layerCount
		sub.baseArrayLayer, sub.layerCount = 0, 1
		offset.z = int32(c.OriginZ)
	}
	return sub, offset, depth
}

func (h *Headless) copyBufferToTexture(fc *frameCtx, cp *driver.GPUCopyOp) {
	src := h.buffers[cp.SrcID]
	dst := h.textures[cp.DstID]
	if src == nil || dst == nil {
		h.fail(driver.GPUErrorInvalidDescriptor, "CopyBufferToTexture: missing resource src=%d dst=%d", cp.SrcID, cp.DstID)
		return
	}
	bw, bh := dst.format.BlockSize()
	bpb := dst.format.BytesPerBlock()
	if bw == 0 || bh == 0 || bpb == 0 {
		return
	}
	cmd, err := fc.ensureCmd()
	if err != nil {
		h.fail(driver.GPUErrorFailed, "CopyBufferToTexture: %v", err)
		return
	}
	h.transitionImage(cmd, dst, vkImageLayoutTransferDstOptimal)
	sub, offset, depth := dst.copyImages(cp.DstTex, cp.Layers)
	// The buffer's row pitch and RowsPerImage count blocks; Vulkan takes both in texels.
	region := vkBufferImageCopy{
		bufferOffset:      cp.SrcLayout.Offset,
		bufferRowLength:   cp.SrcLayout.BytesPerRow / bpb * bw,
		bufferImageHeight: cp.SrcLayout.RowsPerImage * bh,
		imageSubresource:  sub,
		imageOffset:       offset,
		imageExtent:       vkExtent3D{width: max(cp.Width, 1), height: max(cp.Height, 1), depth: depth},
	}
	vkCall(h.fn.cmdCopyBufToImg, cmd, uintptr(src.handle), uintptr(dst.image), vkImageLayoutTransferDstOptimal, 1, uintptr(unsafe.Pointer(&region)))
	runtime.KeepAlive(&region)
	h.transitionImage(cmd, dst, vkImageLayoutGeneral)
	fc.markTransferWrite()
}

func (h *Headless) copyTextureToTexture(fc *frameCtx, cp *driver.GPUCopyOp) {
	src := h.textures[cp.SrcID]
	dst := h.textures[cp.DstID]
	if src == nil || dst == nil {
		h.fail(driver.GPUErrorInvalidDescriptor, "CopyTextureToTexture: missing texture src=%d dst=%d", cp.SrcID, cp.DstID)
		return
	}
	cmd, err := fc.ensureCmd()
	if err != nil {
		h.fail(driver.GPUErrorFailed, "CopyTextureToTexture: %v", err)
		return
	}
	h.transitionImage(cmd, src, vkImageLayoutTransferSrcOptimal)
	h.transitionImage(cmd, dst, vkImageLayoutTransferDstOptimal)
	region := vkImageCopy{extent: vkExtent3D{width: max(cp.Width, 1), height: max(cp.Height, 1)}}
	var srcDepth, dstDepth uint32
	region.srcSubresource, region.srcOffset, srcDepth = src.copyImages(cp.SrcTex, cp.Layers)
	region.dstSubresource, region.dstOffset, dstDepth = dst.copyImages(cp.DstTex, cp.Layers)
	// Between a 3D image and an array, one end counts slices and the other layers.
	region.extent.depth = max(srcDepth, dstDepth)
	vkCall(h.fn.cmdCopyImage, cmd, uintptr(src.image), vkImageLayoutTransferSrcOptimal, uintptr(dst.image), vkImageLayoutTransferDstOptimal, 1, uintptr(unsafe.Pointer(&region)))
	runtime.KeepAlive(&region)
	h.transitionImage(cmd, src, vkImageLayoutGeneral)
	h.transitionImage(cmd, dst, vkImageLayoutGeneral)
	fc.markTransferWrite()
}

func (h *Headless) recordReadTexture(fc *frameCtx, op *driver.GPUResourceOp) {
	rb := pendingReadback{id: op.ReadbackID, isTexture: true, isSurface: op.ReadbackSurface}
	if op.ReadbackSurface {
		fc.readbacks = append(fc.readbacks, rb)
		return
	}
	tex := h.textures[op.ID]
	if tex == nil {
		rb.errMessage = fmt.Sprintf("there is no texture %d to read", op.ID)
		fc.readbacks = append(fc.readbacks, rb)
		return
	}
	bpp := tex.format.BytesPerPixel()
	if bpp == 0 {
		rb.errMessage = fmt.Sprintf("cannot read texture format %s", tex.format)
		fc.readbacks = append(fc.readbacks, rb)
		return
	}
	mipW, mipH := driver.GPUMipSize(tex.width, tex.height, op.ReadbackRegion.MipLevel)
	w := op.ReadbackRegion.Width
	if w == 0 {
		w = mipW - min(op.ReadbackRegion.X, mipW)
	}
	ht := op.ReadbackRegion.Height
	if ht == 0 {
		ht = mipH - min(op.ReadbackRegion.Y, mipH)
	}
	size := uint64(w) * uint64(ht) * uint64(bpp)
	if size == 0 {
		fc.readbacks = append(fc.readbacks, rb)
		return
	}
	cmd, err := fc.ensureCmd()
	if err != nil {
		rb.errMessage = err.Error()
		fc.readbacks = append(fc.readbacks, rb)
		return
	}
	st, off, err := h.allocStaging(fc.slot, size, true, false)
	if err != nil {
		rb.errMessage = err.Error()
		fc.readbacks = append(fc.readbacks, rb)
		return
	}
	h.transitionImage(cmd, tex, vkImageLayoutTransferSrcOptimal)
	region := vkBufferImageCopy{
		bufferOffset: off,
		imageSubresource: vkImageSubresourceLayers{
			aspectMask:     vkImageAspectColorBit,
			mipLevel:       op.ReadbackRegion.MipLevel,
			baseArrayLayer: op.ReadbackRegion.ArrayLayer,
			layerCount:     1,
		},
		imageOffset: vkOffset3D{x: int32(op.ReadbackRegion.X), y: int32(op.ReadbackRegion.Y), z: int32(op.ReadbackRegion.Z)},
		imageExtent: vkExtent3D{width: w, height: ht, depth: 1},
	}
	vkCall(h.fn.cmdCopyImgToBuf, cmd, uintptr(tex.image), vkImageLayoutTransferSrcOptimal, uintptr(st.handle), 1, uintptr(unsafe.Pointer(&region)))
	runtime.KeepAlive(&region)
	h.transitionImage(cmd, tex, vkImageLayoutGeneral)
	h.cmdMemoryBarrier(cmd, vkStageTransferBit, vkStageHostBit, vkAccessTransferWriteBit, vkAccessHostReadBit)

	rb.buf = st
	rb.offset = off
	rb.size = size
	rb.width = w
	rb.height = ht
	rb.bpp = bpp
	rb.swapBGRA = tex.format.IsBGRA()
	fc.readbacks = append(fc.readbacks, rb)
}

func (h *Headless) createSampler(id driver.GPUID, desc *driver.GPUSamplerDesc) {
	if old := h.samplers[id]; old != 0 {
		s := old
		h.deferDestroy(func() { vkCall(h.fn.destroySampler, h.device, uintptr(s), 0) })
		delete(h.samplers, id)
	}
	var d driver.GPUSamplerDesc
	if desc != nil {
		d = *desc
	}
	vkFilter := func(m driver.GPUFilterMode) uint32 {
		if m == driver.GPUFilterLinear {
			return vkFilterLinear
		}
		return vkFilterNearest
	}
	vkMip := func(m driver.GPUFilterMode) uint32 {
		if m == driver.GPUFilterLinear {
			return vkSamplerMipmapModeLinear
		}
		return vkSamplerMipmapModeNearest
	}
	vkAddr := func(a driver.GPUAddressMode) uint32 {
		switch a {
		case driver.GPUAddressRepeat:
			return vkSamplerAddrRepeat
		case driver.GPUAddressMirrorRepeat:
			return vkSamplerAddrMirroredRepeat
		default:
			return vkSamplerAddrClampToEdge
		}
	}
	maxLOD := d.MaxLOD
	if maxLOD == 0 {
		maxLOD = 1000
	}
	sci := vkSamplerCreateInfo{
		sType:        vkStructSamplerCreateInfo,
		magFilter:    vkFilter(d.MagFilter),
		minFilter:    vkFilter(d.MinFilter),
		mipmapMode:   vkMip(d.MipmapFilter),
		addressModeU: vkAddr(d.AddressU),
		addressModeV: vkAddr(d.AddressV),
		addressModeW: vkAddr(d.AddressW),
		minLod:       d.MinLOD,
		maxLod:       maxLOD,
		borderColor:  vkBorderColorFloatTransBlack,
	}
	if d.Compare != driver.GPUCompareUndefined {
		sci.compareEnable = 1
		sci.compareOp = uint32(d.Compare) - 1
	}
	var s uint64
	r := int32(vkCall(h.fn.createSampler, h.device, uintptr(unsafe.Pointer(&sci)), 0, uintptr(unsafe.Pointer(&s))))
	runtime.KeepAlive(&sci)
	if r != vkSuccess || s == 0 {
		h.fail(driver.GPUErrorFailed, "vkCreateSampler(%d) failed (VkResult %d)", id, r)
		return
	}
	h.samplers[id] = s
}
