package gpu

import (
	"fmt"
	"math"
	"slices"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// AccelBuildFlags configures acceleration structure construction and whether
// in-place refit (RefitBLAS / RefitTLAS) is allowed.
type AccelBuildFlags uint32

const (
	// AccelBuildAllowUpdate allows subsequent RefitBLAS / RefitTLAS calls after
	// vertex positions or instance transforms change.
	AccelBuildAllowUpdate AccelBuildFlags = AccelBuildFlags(driver.GPUAccelBuildAllowUpdate)
	// AccelBuildPreferFastTrace hints that traversal quality should be preferred over build time.
	AccelBuildPreferFastTrace AccelBuildFlags = AccelBuildFlags(driver.GPUAccelBuildPreferFastTrace)
	// AccelBuildPreferFastBuild hints that build speed should be preferred over traversal quality.
	AccelBuildPreferFastBuild AccelBuildFlags = AccelBuildFlags(driver.GPUAccelBuildPreferFastBuild)

	accelBuildFlagsMask = AccelBuildAllowUpdate | AccelBuildPreferFastTrace | AccelBuildPreferFastBuild
)

// AccelGeometryFlags configures per-geometry ray-intersection behavior inside a BLAS.
type AccelGeometryFlags uint32

const (
	// AccelGeometryOpaque marks triangles as opaque so ray queries commit hits
	// directly without pausing for candidate confirmation unless overridden.
	AccelGeometryOpaque AccelGeometryFlags = AccelGeometryFlags(driver.GPUAccelGeometryOpaque)
	// AccelGeometryNoDuplicateAnyHit guarantees at most one candidate invocation per triangle per ray.
	AccelGeometryNoDuplicateAnyHit AccelGeometryFlags = AccelGeometryFlags(driver.GPUAccelGeometryNoDuplicateAnyHit)

	accelGeometryFlagsMask = AccelGeometryOpaque | AccelGeometryNoDuplicateAnyHit
)

// AccelInstanceFlags configures per-instance ray-intersection behavior inside a TLAS.
type AccelInstanceFlags uint32

const (
	// AccelInstanceTriangleCullDisable disables front/back face culling for this instance.
	AccelInstanceTriangleCullDisable AccelInstanceFlags = AccelInstanceFlags(driver.GPUAccelInstanceTriangleCullDisable)
	// AccelInstanceTriangleFrontFaceCCW treats counter-clockwise winding (as viewed from the ray origin) as front-facing instead of the default clockwise winding.
	AccelInstanceTriangleFrontFaceCCW AccelInstanceFlags = AccelInstanceFlags(driver.GPUAccelInstanceTriangleFrontFaceCCW)
	// AccelInstanceForceOpaque forces all geometries in this instance to behave as opaque unless overridden by ray flags.
	AccelInstanceForceOpaque AccelInstanceFlags = AccelInstanceFlags(driver.GPUAccelInstanceForceOpaque)
	// AccelInstanceForceNonOpaque forces all geometries in this instance to behave as non-opaque unless overridden by ray flags.
	AccelInstanceForceNonOpaque AccelInstanceFlags = AccelInstanceFlags(driver.GPUAccelInstanceForceNonOpaque)

	accelInstanceFlagsMask = AccelInstanceTriangleCullDisable | AccelInstanceTriangleFrontFaceCCW | AccelInstanceForceOpaque | AccelInstanceForceNonOpaque
)

const maxAccelCustomIndex = 0x00FFFFFF

// IdentityTransform returns the 3x4 row-major affine identity matrix for TLASInstance.Transform.
func IdentityTransform() [3][4]float32 {
	return [3][4]float32{
		{1, 0, 0, 0},
		{0, 1, 0, 0},
		{0, 0, 1, 0},
	}
}

// BLASTriangleGeometry describes one triangle mesh geometry referencing vertex
// and optional index buffers inside a BLAS.
type BLASTriangleGeometry struct {
	VertexBuffer *Buffer
	VertexOffset uint64
	VertexStride uint64       // 0 defaults to VertexFormat's byte size
	VertexCount  uint32       // non-indexed geometries require a positive multiple of 3
	VertexFormat VertexFormat // 0 defaults to VertexFloat32x3; supports Float32x2, Float32x3, Float32x4
	IndexBuffer  *Buffer      // optional; nil for non-indexed triangle lists
	IndexOffset  uint64
	IndexCount   uint32      // required when IndexBuffer != nil; must be a positive multiple of 3
	IndexFormat  IndexFormat // IndexUint16 or IndexUint32
	Flags        AccelGeometryFlags
}

// BLASDesc configures Device.CreateBLAS.
type BLASDesc struct {
	Label      string
	Flags      AccelBuildFlags
	Geometries []BLASTriangleGeometry
}

// TLASInstance describes one BLAS instance placed in a TLAS.
type TLASInstance struct {
	BLAS        *BLAS
	Transform   [3][4]float32 // 3x4 row-major affine object-to-world matrix; use IdentityTransform() for identity
	CustomIndex uint32        // 24-bit user-defined custom index (0..0x00FFFFFF)
	Mask        uint8         // 8-bit visibility mask (0xFF visible to all rays, 0 hidden)
	Flags       AccelInstanceFlags
}

// TLASDesc configures Device.CreateTLAS.
type TLASDesc struct {
	Label        string
	Flags        AccelBuildFlags
	MaxInstances uint32
}

// BLAS is a bottom-level acceleration structure holding triangle geometry for ray queries.
//
// ID, Valid, Epoch and Flags may be called from any goroutine, concurrently with Close and with a device loss on the engine goroutine; every other method is engine-goroutine only.
type BLAS struct {
	dev        atomic.Pointer[Device]
	id         driver.GPUID
	epoch      atomic.Uint32
	flags      AccelBuildFlags
	geometries []BLASTriangleGeometry
	driverGeom []driver.GPUBLASTriangleGeometry
	closed     atomic.Bool
	cleanup    func()
}

// ID returns the BLAS's stable backend handle.
func (b *BLAS) ID() uint64 { return uint64(b.id) }

// Epoch returns the Device generation that created b.
func (b *BLAS) Epoch() uint32 {
	if b == nil {
		return 0
	}
	return b.epoch.Load()
}

// Valid reports whether b is open and belongs to a live Device.
func (b *BLAS) Valid() bool {
	if b == nil || b.closed.Load() {
		return false
	}
	dev := b.dev.Load()
	return dev != nil && dev.alive() && b.epoch.Load() == dev.generation
}

// Flags returns the build flags b was created with.
func (b *BLAS) Flags() AccelBuildFlags {
	if b == nil {
		return 0
	}
	return b.flags
}

func (b *BLAS) detachOnLost() {
	if b == nil || b.closed.Swap(true) {
		return
	}
	unbind(&b.cleanup)
	b.geometries = nil
	b.driverGeom = nil
	b.dev.Store(nil)
}

// Close releases the BLAS immediately. Safe to call multiple times.
func (b *BLAS) Close() error {
	if b == nil || b.closed.Swap(true) {
		return nil
	}
	unbind(&b.cleanup)
	b.geometries = nil
	b.driverGeom = nil
	if dev := b.dev.Swap(nil); dev != nil {
		dev.untrackEphemeral(b)
		if dev.alive() && b.epoch.Load() == dev.generation {
			dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroyBLAS, ID: b.id})
		}
	}
	return nil
}

// TLAS is a top-level acceleration structure holding transformed BLAS instances that can be bound in a BindGroup for ray queries.
//
// ID, Valid, Epoch, Flags and MaxInstances may be called from any goroutine, concurrently with Close and with a device loss on the engine goroutine; every other method is engine-goroutine only.
type TLAS struct {
	dev          atomic.Pointer[Device]
	id           driver.GPUID
	epoch        atomic.Uint32
	flags        AccelBuildFlags
	maxInstances uint32
	closed       atomic.Bool
	cleanup      func()
}

// ID returns the TLAS's stable backend handle.
func (t *TLAS) ID() uint64 { return uint64(t.id) }

// Epoch returns the Device generation that created t.
func (t *TLAS) Epoch() uint32 {
	if t == nil {
		return 0
	}
	return t.epoch.Load()
}

// Valid reports whether t is open and belongs to a live Device.
func (t *TLAS) Valid() bool {
	if t == nil || t.closed.Load() {
		return false
	}
	dev := t.dev.Load()
	return dev != nil && dev.alive() && t.epoch.Load() == dev.generation
}

// Flags returns the build flags t was created with.
func (t *TLAS) Flags() AccelBuildFlags {
	if t == nil {
		return 0
	}
	return t.flags
}

// MaxInstances returns the maximum instance capacity t was created with.
func (t *TLAS) MaxInstances() uint32 {
	if t == nil {
		return 0
	}
	return t.maxInstances
}

func (t *TLAS) detachOnLost() {
	if t == nil || t.closed.Swap(true) {
		return
	}
	unbind(&t.cleanup)
	t.dev.Store(nil)
}

// Close releases the TLAS immediately. Safe to call multiple times.
func (t *TLAS) Close() error {
	if t == nil || t.closed.Swap(true) {
		return nil
	}
	unbind(&t.cleanup)
	if dev := t.dev.Swap(nil); dev != nil {
		dev.untrackEphemeral(t)
		if dev.alive() && t.epoch.Load() == dev.generation {
			dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroyTLAS, ID: t.id})
		}
	}
	return nil
}

// SupportsRayQuery reports whether the active device supports acceleration
// structures (BLAS/TLAS) and ray queries.
func (d *Device) SupportsRayQuery() bool {
	return d != nil && d.features.RayQuery
}

// SupportsHardwareRayQuery reports whether dedicated hardware traces ray
// queries on the active device rather than shader cores; implies SupportsRayQuery.
func (d *Device) SupportsHardwareRayQuery() bool {
	return d != nil && d.features.RayQuery && d.features.RayQueryHardware
}

func validateAccelBuildFlags(flags AccelBuildFlags) error {
	if flags&^accelBuildFlagsMask != 0 {
		return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("unknown acceleration structure build flags 0x%x", uint32(flags))}
	}
	if flags&(AccelBuildPreferFastTrace|AccelBuildPreferFastBuild) == (AccelBuildPreferFastTrace | AccelBuildPreferFastBuild) {
		return Error{Code: ErrInvalidDescriptor, Message: "AccelBuildPreferFastTrace and AccelBuildPreferFastBuild are mutually exclusive"}
	}
	return nil
}

func (d *Device) validateBLASGeometries(geoms []BLASTriangleGeometry) ([]driver.GPUBLASTriangleGeometry, error) {
	if len(geoms) == 0 {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "BLAS requires at least one geometry"}
	}
	if d.limits.MaxBLASGeometries > 0 && uint32(len(geoms)) > d.limits.MaxBLASGeometries {
		return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("BLAS geometry count %d exceeds limit %d", len(geoms), d.limits.MaxBLASGeometries)}
	}
	var totalTris uint64
	out := make([]driver.GPUBLASTriangleGeometry, len(geoms))
	for i, g := range geoms {
		if g.Flags&^accelGeometryFlagsMask != 0 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d has unknown flags 0x%x", i, uint32(g.Flags))}
		}
		if g.VertexBuffer == nil || !g.VertexBuffer.Valid() || g.VertexBuffer.dev.Load() != d || g.VertexBuffer.epoch.Load() != d.generation {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d requires a live VertexBuffer", i)}
		}
		if g.VertexBuffer.usage&(UsageVertex|UsageStorage) == 0 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d vertex buffer lacks UsageVertex or UsageStorage", i)}
		}
		vfmt := g.VertexFormat
		if vfmt == 0 {
			vfmt = VertexFloat32x3
		}
		switch vfmt {
		case VertexFloat32x2, VertexFloat32x3, VertexFloat32x4:
		default:
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d unsupported vertex position format %d", i, vfmt)}
		}
		elemSize := driver.GPUVertexFormat(vfmt).ByteSize()
		stride := g.VertexStride
		if stride == 0 {
			stride = elemSize
		}
		if stride < elemSize || stride%4 != 0 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d vertex stride %d must be 4-byte aligned and at least %d", i, stride, elemSize)}
		}
		if g.VertexCount == 0 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d VertexCount must be positive", i)}
		}
		if g.VertexOffset%4 != 0 || g.VertexOffset > g.VertexBuffer.size.Load() {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d vertex buffer offset out of range or misaligned", i)}
		}
		avail := g.VertexBuffer.size.Load() - g.VertexOffset
		if elemSize > avail || (g.VertexCount > 1 && uint64(g.VertexCount-1) > (avail-elemSize)/stride) {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d vertex buffer range exceeds buffer size %d", i, g.VertexBuffer.size.Load())}
		}

		var idxBufID driver.GPUID
		var triCount uint64
		if g.IndexBuffer != nil {
			if !g.IndexBuffer.Valid() || g.IndexBuffer.dev.Load() != d || g.IndexBuffer.epoch.Load() != d.generation {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d requires a live IndexBuffer", i)}
			}
			if g.IndexBuffer.usage&(UsageIndex|UsageStorage) == 0 {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d index buffer lacks UsageIndex or UsageStorage", i)}
			}
			var idxSize uint64
			switch g.IndexFormat {
			case IndexUint16:
				idxSize = 2
			case IndexUint32:
				idxSize = 4
			default:
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d unsupported index format %d", i, g.IndexFormat)}
			}
			if g.IndexCount == 0 || g.IndexCount%3 != 0 {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d IndexCount %d must be a positive multiple of 3", i, g.IndexCount)}
			}
			if g.IndexOffset%idxSize != 0 || g.IndexOffset > g.IndexBuffer.size.Load() {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d index buffer offset out of range or misaligned", i)}
			}
			iAvail := g.IndexBuffer.size.Load() - g.IndexOffset
			if uint64(g.IndexCount) > iAvail/idxSize {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d index buffer range exceeds buffer size %d", i, g.IndexBuffer.size.Load())}
			}
			idxBufID = g.IndexBuffer.id.Load()
			triCount = uint64(g.IndexCount / 3)
		} else {
			if g.IndexCount != 0 {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d IndexCount must be 0 when IndexBuffer is nil", i)}
			}
			if g.VertexCount%3 != 0 {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("geometry %d non-indexed VertexCount %d must be a multiple of 3", i, g.VertexCount)}
			}
			triCount = uint64(g.VertexCount / 3)
		}

		totalTris += triCount
		if d.limits.MaxBLASTriangles > 0 && totalTris > uint64(d.limits.MaxBLASTriangles) {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("BLAS triangle count %d exceeds limit %d", totalTris, d.limits.MaxBLASTriangles)}
		}

		out[i] = driver.GPUBLASTriangleGeometry{
			VertexBuffer: g.VertexBuffer.id.Load(),
			VertexOffset: g.VertexOffset,
			VertexStride: stride,
			VertexCount:  g.VertexCount,
			VertexFormat: driver.GPUVertexFormat(vfmt),
			IndexBuffer:  idxBufID,
			IndexOffset:  g.IndexOffset,
			IndexCount:   g.IndexCount,
			IndexFormat:  driver.GPUIndexFormat(g.IndexFormat),
			Flags:        driver.GPUAccelGeometryFlags(g.Flags),
		}
	}
	return out, nil
}

// CreateBLAS allocates a bottom-level acceleration structure scoped to cx.
// Call Encoder.BuildBLAS before referencing it in a TLAS.
func (d *Device) CreateBLAS(cx *core.Scope, desc BLASDesc) (*BLAS, error) {
	if !d.alive() {
		return nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if !d.SupportsRayQuery() {
		return nil, Error{Code: ErrUnsupported, Message: "acceleration structures and ray queries are not supported on this device"}
	}
	if err := validateAccelBuildFlags(desc.Flags); err != nil {
		return nil, err
	}
	dGeoms, err := d.validateBLASGeometries(desc.Geometries)
	if err != nil {
		return nil, err
	}
	id := d.nextID()
	dd := driver.GPUBLASDesc{
		Label:      debugLabel(desc.Label),
		Flags:      driver.GPUAccelBuildFlags(desc.Flags),
		Geometries: dGeoms,
	}
	d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateBLAS, ID: id, BLAS: &dd})
	b := &BLAS{
		id:         id,
		flags:      desc.Flags,
		geometries: slices.Clone(desc.Geometries),
		driverGeom: slices.Clone(dGeoms),
	}
	b.dev.Store(d)
	b.epoch.Store(d.generation)
	b.cleanup = d.bindCleanup(cx, b)
	d.trackEphemeral(b)
	return b, nil
}

// CreateTLAS allocates a top-level acceleration structure scoped to cx.
// Call Encoder.BuildTLAS before binding or querying it.
func (d *Device) CreateTLAS(cx *core.Scope, desc TLASDesc) (*TLAS, error) {
	if !d.alive() {
		return nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if !d.SupportsRayQuery() {
		return nil, Error{Code: ErrUnsupported, Message: "acceleration structures and ray queries are not supported on this device"}
	}
	if err := validateAccelBuildFlags(desc.Flags); err != nil {
		return nil, err
	}
	if d.limits.MaxTLASInstances > 0 && desc.MaxInstances > d.limits.MaxTLASInstances {
		return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("TLAS MaxInstances %d exceeds limit %d", desc.MaxInstances, d.limits.MaxTLASInstances)}
	}
	id := d.nextID()
	dd := driver.GPUTLASDesc{
		Label:        debugLabel(desc.Label),
		Flags:        driver.GPUAccelBuildFlags(desc.Flags),
		MaxInstances: desc.MaxInstances,
	}
	d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateTLAS, ID: id, TLAS: &dd})
	t := &TLAS{
		id:           id,
		flags:        desc.Flags,
		maxInstances: desc.MaxInstances,
	}
	t.dev.Store(d)
	t.epoch.Store(d.generation)
	t.cleanup = d.bindCleanup(cx, t)
	d.trackEphemeral(t)
	return t, nil
}

func (e *Encoder) checkAccelOp() error {
	if e == nil || e.finished || e.dev == nil {
		return Error{Code: ErrInvalidDescriptor, Message: "encoder is closed"}
	}
	if !e.dev.alive() || e.epoch != e.dev.generation {
		return Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if !e.dev.SupportsRayQuery() {
		return Error{Code: ErrUnsupported, Message: "acceleration structures and ray queries are not supported on this device"}
	}
	return nil
}

func (e *Encoder) recordBLASOp(kind driver.GPUAccelOpKind, blas *BLAS) error {
	if err := e.checkAccelOp(); err != nil {
		return err
	}
	if !blas.Valid() || blas.dev.Load() != e.dev || blas.epoch.Load() != e.epoch {
		return Error{Code: ErrInvalidDescriptor, Message: "requires a live BLAS from this device"}
	}
	if kind == driver.GPUAccelRefitBLAS && blas.flags&AccelBuildAllowUpdate == 0 {
		return Error{Code: ErrInvalidDescriptor, Message: "BLAS was not created with AccelBuildAllowUpdate"}
	}
	for i, g := range blas.geometries {
		if !g.VertexBuffer.Valid() || g.VertexBuffer.dev.Load() != e.dev || g.VertexBuffer.epoch.Load() != e.epoch {
			return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("BLAS geometry %d vertex buffer is closed or invalid", i)}
		}
		if g.IndexBuffer != nil && (!g.IndexBuffer.Valid() || g.IndexBuffer.dev.Load() != e.dev || g.IndexBuffer.epoch.Load() != e.epoch) {
			return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("BLAS geometry %d index buffer is closed or invalid", i)}
		}
	}
	e.accelOps = append(e.accelOps, driver.GPUAccelOp{
		Kind:        kind,
		PassIndex:   len(e.passes),
		AfterCopies: len(e.copies),
		ID:          blas.id,
		Geometries:  slices.Clone(blas.driverGeom),
	})
	return nil
}

// BuildBLAS records a bottom-level acceleration structure build on e, ordered
// after preceding copies/passes and before subsequent TLAS builds or passes.
func (e *Encoder) BuildBLAS(blas *BLAS) error {
	return e.recordBLASOp(driver.GPUAccelBuildBLAS, blas)
}

// RefitBLAS records an in-place refit of blas after vertex buffer updates.
// blas must have been created with AccelBuildAllowUpdate and built beforehand.
func (e *Encoder) RefitBLAS(blas *BLAS) error {
	return e.recordBLASOp(driver.GPUAccelRefitBLAS, blas)
}

func isFiniteTransform(m *[3][4]float32) bool {
	const expMask = 0x7f800000
	return math.Float32bits(m[0][0])&expMask != expMask &&
		math.Float32bits(m[0][1])&expMask != expMask &&
		math.Float32bits(m[0][2])&expMask != expMask &&
		math.Float32bits(m[0][3])&expMask != expMask &&
		math.Float32bits(m[1][0])&expMask != expMask &&
		math.Float32bits(m[1][1])&expMask != expMask &&
		math.Float32bits(m[1][2])&expMask != expMask &&
		math.Float32bits(m[1][3])&expMask != expMask &&
		math.Float32bits(m[2][0])&expMask != expMask &&
		math.Float32bits(m[2][1])&expMask != expMask &&
		math.Float32bits(m[2][2])&expMask != expMask &&
		math.Float32bits(m[2][3])&expMask != expMask
}

func (e *Encoder) recordTLASOp(kind driver.GPUAccelOpKind, tlas *TLAS, instances []TLASInstance) error {
	if err := e.checkAccelOp(); err != nil {
		return err
	}
	dev := e.dev
	epoch := e.epoch
	if tlas == nil || tlas.closed.Load() || tlas.dev.Load() != dev || tlas.epoch.Load() != epoch {
		return Error{Code: ErrInvalidDescriptor, Message: "requires a live TLAS from this device"}
	}
	if kind == driver.GPUAccelRefitTLAS && tlas.flags&AccelBuildAllowUpdate == 0 {
		return Error{Code: ErrInvalidDescriptor, Message: "TLAS was not created with AccelBuildAllowUpdate"}
	}
	if uint32(len(instances)) > tlas.maxInstances {
		return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("instance count %d exceeds TLAS MaxInstances %d", len(instances), tlas.maxInstances)}
	}
	if dev.limits.MaxTLASInstances > 0 && uint32(len(instances)) > dev.limits.MaxTLASInstances {
		return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("instance count %d exceeds limit %d", len(instances), dev.limits.MaxTLASInstances)}
	}
	dInsts := make([]driver.GPUTLASInstance, len(instances))
	var lastBLAS *BLAS
	for i := range instances {
		inst := &instances[i]
		b := inst.BLAS
		if b == nil {
			return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("instance %d references a closed or invalid BLAS", i)}
		}
		if b != lastBLAS {
			if b.closed.Load() || b.dev.Load() != dev || b.epoch.Load() != epoch {
				return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("instance %d references a closed or invalid BLAS", i)}
			}
			lastBLAS = b
		}
		if inst.CustomIndex > maxAccelCustomIndex {
			return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("instance %d CustomIndex 0x%x exceeds 24-bit maximum 0x%x", i, inst.CustomIndex, maxAccelCustomIndex)}
		}
		if inst.Flags&^accelInstanceFlagsMask != 0 {
			return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("instance %d has unknown flags 0x%x", i, uint32(inst.Flags))}
		}
		if inst.Flags&(AccelInstanceForceOpaque|AccelInstanceForceNonOpaque) == (AccelInstanceForceOpaque | AccelInstanceForceNonOpaque) {
			return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("instance %d AccelInstanceForceOpaque and AccelInstanceForceNonOpaque are mutually exclusive", i)}
		}
		if !isFiniteTransform(&inst.Transform) {
			return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("instance %d Transform contains non-finite value", i)}
		}
		dInsts[i] = driver.GPUTLASInstance{
			BLAS:        b.id,
			Transform:   inst.Transform,
			CustomIndex: inst.CustomIndex,
			Mask:        inst.Mask,
			Flags:       driver.GPUAccelInstanceFlags(inst.Flags),
		}
	}
	e.accelOps = append(e.accelOps, driver.GPUAccelOp{
		Kind:        kind,
		PassIndex:   len(e.passes),
		AfterCopies: len(e.copies),
		ID:          tlas.id,
		Instances:   dInsts,
	})
	return nil
}

// BuildTLAS records a top-level acceleration structure build on e, ordered
// after preceding copies/BLAS builds and before subsequent compute/render passes.
func (e *Encoder) BuildTLAS(tlas *TLAS, instances []TLASInstance) error {
	return e.recordTLASOp(driver.GPUAccelBuildTLAS, tlas, instances)
}

// RefitTLAS records an in-place refit of tlas after instance transforms or
// referenced BLAS bounds changed. tlas must have been created with
// AccelBuildAllowUpdate and built beforehand with the same instance count.
func (e *Encoder) RefitTLAS(tlas *TLAS, instances []TLASInstance) error {
	return e.recordTLASOp(driver.GPUAccelRefitTLAS, tlas, instances)
}

// BuildBLAS records a bottom-level acceleration structure build on the frame's encoder.
func (f *Frame) BuildBLAS(blas *BLAS) error {
	if f == nil {
		return Error{Code: ErrInvalidDescriptor, Message: "encoder is closed"}
	}
	return f.enc.BuildBLAS(blas)
}

// RefitBLAS records an in-place BLAS refit on the frame's encoder.
func (f *Frame) RefitBLAS(blas *BLAS) error {
	if f == nil {
		return Error{Code: ErrInvalidDescriptor, Message: "encoder is closed"}
	}
	return f.enc.RefitBLAS(blas)
}

// BuildTLAS records a top-level acceleration structure build on the frame's encoder.
func (f *Frame) BuildTLAS(tlas *TLAS, instances []TLASInstance) error {
	if f == nil {
		return Error{Code: ErrInvalidDescriptor, Message: "encoder is closed"}
	}
	return f.enc.BuildTLAS(tlas, instances)
}

// RefitTLAS records an in-place TLAS refit on the frame's encoder.
func (f *Frame) RefitTLAS(tlas *TLAS, instances []TLASInstance) error {
	if f == nil {
		return Error{Code: ErrInvalidDescriptor, Message: "encoder is closed"}
	}
	return f.enc.RefitTLAS(tlas, instances)
}
