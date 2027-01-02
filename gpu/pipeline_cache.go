package gpu

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

const (
	pipelineCacheFormatVersion = 1
	// pipelineCacheTranslatorVersion is bumped whenever a shader translator changes
	// its emitted backend source or metadata so persisted caches never serve stale
	// pre-fix artifacts across upgrades.
	pipelineCacheTranslatorVersion = 10
)

var (
	defaultTranslatorVersion        = computeDefaultTranslatorVersion()
	pipelineTranslatorVersionSource func() string // optional test hook
)

func currentTranslatorVersion() string {
	if pipelineTranslatorVersionSource != nil {
		return pipelineTranslatorVersionSource()
	}
	return defaultTranslatorVersion
}

func computeDefaultTranslatorVersion() string {
	modVer := ""
	if bi, ok := debug.ReadBuildInfo(); ok {
		const nsgoModulePath = "github.com/nsgo-dev/nsgo"
		if bi.Main.Path == nsgoModulePath {
			modVer = bi.Main.Version
		} else {
			for _, dep := range bi.Deps {
				if dep.Path == nsgoModulePath {
					if dep.Replace != nil && dep.Replace.Version != "" {
						modVer = dep.Replace.Version
					} else {
						modVer = dep.Version
					}
					break
				}
			}
		}
	}
	if modVer == "" {
		modVer = "unknown"
	}
	return fmt.Sprintf("%d:%s", pipelineCacheTranslatorVersion, modVer)
}

// PipelineCacheStats reports cache hit, miss, store, and compilation counts for a PipelineCache.
type PipelineCacheStats struct {
	Hits         uint64
	Misses       uint64
	Stores       uint64
	Entries      int
	Compilations uint64
}

type pipelineCacheRecord struct {
	Version           int                          `json:"version"`
	TranslatorVersion string                       `json:"translator_version,omitempty"`
	Key               string                       `json:"key"`
	Label             string                       `json:"label,omitempty"`
	Artifacts         *driver.GPUPipelineArtifacts `json:"artifacts"`
}

// PipelineCache persists compiled GPU pipeline target artifacts (MSL, HLSL, GLSL 3.30/4.30, GLSL ES 3.00/3.10, WGSL, and optional backend PSO/binary archive blobs) across launches so subsequent runs reuse cached pipelines without shader recompilation or first-draw hitches.
//
// Metadata and portable shader artifacts are stored as deterministic, versioned JSON files (never encoding/gob). PipelineCache is safe for concurrent use by asynchronous precompilation goroutines.
type PipelineCache struct {
	mu           sync.RWMutex
	dir          string
	entries      map[string]*driver.GPUPipelineArtifacts
	blobs        map[string][]byte
	hits         atomic.Uint64
	misses       atomic.Uint64
	stores       atomic.Uint64
	compilations atomic.Uint64
}

// NewPipelineCache opens or creates a persistent PipelineCache backed by dir. When dir is empty, the cache operates in memory only. Existing valid cache entries in dir are loaded immediately so a second launch hits the cache with zero shader recompilation.
func NewPipelineCache(dir string) (*PipelineCache, error) {
	c := &PipelineCache{
		dir:     dir,
		entries: map[string]*driver.GPUPipelineArtifacts{},
		blobs:   map[string][]byte{},
	}
	if dir == "" {
		return c, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("gpu: create pipeline cache dir: %w", err)
	}
	if err := c.loadFromDir(); err != nil {
		return nil, err
	}
	return c, nil
}

// NewMemoryPipelineCache creates an in-memory PipelineCache with no disk I/O.
func NewMemoryPipelineCache() *PipelineCache {
	return &PipelineCache{
		entries: map[string]*driver.GPUPipelineArtifacts{},
		blobs:   map[string][]byte{},
	}
}

// Dir returns the cache's backing directory, or "" for an in-memory cache.
func (c *PipelineCache) Dir() string {
	if c == nil {
		return ""
	}
	return c.dir
}

// CacheStats returns a snapshot of the cache's hit, miss, store, entry, and shader compilation counters.
func (c *PipelineCache) CacheStats() PipelineCacheStats {
	if c == nil {
		return PipelineCacheStats{}
	}
	c.mu.RLock()
	entries := len(c.entries)
	hits := c.hits.Load()
	misses := c.misses.Load()
	stores := c.stores.Load()
	compilations := c.compilations.Load()
	c.mu.RUnlock()
	return PipelineCacheStats{
		Hits:         hits,
		Misses:       misses,
		Stores:       stores,
		Entries:      entries,
		Compilations: compilations,
	}
}

// ResetStats zeroes hit, miss, store, and compilation counters while keeping all cached entries intact.
func (c *PipelineCache) ResetStats() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.hits.Store(0)
	c.misses.Store(0)
	c.stores.Store(0)
	c.compilations.Store(0)
	c.mu.Unlock()
}

// Has reports whether an entry with deterministic key exists in the cache.
func (c *PipelineCache) Has(key string) bool {
	if c == nil || key == "" {
		return false
	}
	c.mu.RLock()
	_, ok := c.entries[key]
	c.mu.RUnlock()
	return ok
}

// Clear removes all cached pipeline entries and backend blobs from memory and from the backing directory (if any).
func (c *PipelineCache) Clear() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
	clear(c.blobs)
	c.hits.Store(0)
	c.misses.Store(0)
	c.stores.Store(0)
	c.compilations.Store(0)
	if c.dir == "" {
		return nil
	}
	des, err := os.ReadDir(c.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, de := range des {
		if de.IsDir() {
			continue
		}
		name := de.Name()
		if strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".bin") {
			_ = os.Remove(filepath.Join(c.dir, name))
		}
	}
	return nil
}

// driverBlobs is where a backend keeps its compiled pipelines, nil without a folder. A cache in memory ends with the process, which has those pipelines already, and making a blob is not free: macOS starts a program for each Metal binary archive and leaves a folder behind.
func (c *PipelineCache) driverBlobs() driver.GPUPipelineBlobCache {
	if c == nil || c.Dir() == "" {
		return nil
	}
	return c
}

// PutBackendBlob persists an opaque backend-native compiled pipeline cache blob (for example a Metal binary archive, Vulkan VkPipelineCache, or D3D11/12 PSO library) associated with key and backend name (e.g. "metal", "vulkan", "d3d11").
func (c *PipelineCache) PutBackendBlob(key, backend string, data []byte) error {
	if c == nil || key == "" || backend == "" {
		return nil
	}
	safeBackend := sanitizeCacheToken(backend)
	if safeBackend == "" {
		return Error{Code: ErrInvalidDescriptor, Message: "invalid backend cache token"}
	}
	cp := bytes.Clone(data)
	bk := key + "." + safeBackend
	c.mu.Lock()
	c.blobs[bk] = cp
	dir := c.dir
	c.mu.Unlock()
	if dir == "" {
		return nil
	}
	return writeFileAtomic(filepath.Join(dir, bk+".bin"), cp)
}

// GetBackendBlob retrieves a previously stored backend-native binary cache blob for key and backend name.
func (c *PipelineCache) GetBackendBlob(key, backend string) ([]byte, bool) {
	if c == nil || key == "" || backend == "" {
		return nil, false
	}
	safeBackend := sanitizeCacheToken(backend)
	if safeBackend == "" {
		return nil, false
	}
	bk := key + "." + safeBackend
	c.mu.RLock()
	b, ok := c.blobs[bk]
	dir := c.dir
	c.mu.RUnlock()
	if ok {
		return bytes.Clone(b), true
	}
	if dir == "" {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(dir, bk+".bin"))
	if err != nil {
		return nil, false
	}
	c.mu.Lock()
	c.blobs[bk] = raw
	c.mu.Unlock()
	return bytes.Clone(raw), true
}

func sanitizeCacheToken(s string) string {
	clean := true
	for i := range len(s) {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (c *PipelineCache) loadFromDir() error {
	des, err := os.ReadDir(c.dir)
	if err != nil {
		return fmt.Errorf("gpu: read pipeline cache dir: %w", err)
	}
	for _, de := range des {
		if de.IsDir() {
			continue
		}
		name := de.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(c.dir, name))
		if err != nil {
			continue
		}
		var rec pipelineCacheRecord
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&rec); err != nil {
			// Skip corrupt or incompatible entries gracefully.
			continue
		}
		if rec.Version != pipelineCacheFormatVersion || rec.TranslatorVersion != currentTranslatorVersion() || rec.Key == "" || rec.Artifacts == nil {
			continue
		}
		wantName := rec.Key + ".json"
		if name != wantName {
			continue
		}
		c.entries[rec.Key] = rec.Artifacts
	}
	return nil
}

func (c *PipelineCache) lookup(key string) (*driver.GPUPipelineArtifacts, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	c.mu.RLock()
	art, ok := c.entries[key]
	if ok {
		c.hits.Add(1)
	} else {
		c.misses.Add(1)
	}
	c.mu.RUnlock()
	return art, ok
}

func (c *PipelineCache) store(key, label string, art *driver.GPUPipelineArtifacts) {
	if c == nil || key == "" || art == nil {
		return
	}
	c.mu.Lock()
	c.entries[key] = art
	c.stores.Add(1)
	c.compilations.Add(1)
	dir := c.dir
	c.mu.Unlock()
	if dir == "" {
		return
	}
	rec := pipelineCacheRecord{
		Version:           pipelineCacheFormatVersion,
		TranslatorVersion: currentTranslatorVersion(),
		Key:               key,
		Label:             label,
		Artifacts:         art,
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	_ = writeFileAtomic(filepath.Join(dir, key+".json"), data)
}

func writeFileAtomic(dst string, data []byte) error {
	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, ".nsgo-gpu-cache-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

var pipelineKeyHasherPool = sync.Pool{
	New: func() any { return &pipelineKeyHasher{h: sha256.New()} },
}

type pipelineKeyHasher struct {
	h           hash.Hash
	buf         [256]byte
	sum         [sha256.Size]byte
	hexBuf      [sha256.Size * 2]byte
	n           int
	cachedIR    *shaderir.Program
	cachedIRRaw []byte
	cachedIRErr error
}

func acquirePipelineKeyHasher() *pipelineKeyHasher {
	k := pipelineKeyHasherPool.Get().(*pipelineKeyHasher)
	k.h.Reset()
	k.n = 0
	k.cachedIR = nil
	k.cachedIRRaw = nil
	k.cachedIRErr = nil
	return k
}

func releasePipelineKeyHasher(k *pipelineKeyHasher) {
	k.cachedIR = nil
	k.cachedIRRaw = nil
	k.cachedIRErr = nil
	pipelineKeyHasherPool.Put(k)
}

func (k *pipelineKeyHasher) flush() {
	if k.n > 0 {
		_, _ = k.h.Write(k.buf[:k.n])
		k.n = 0
	}
}

func (k *pipelineKeyHasher) ensure(need int) {
	if k.n+need > len(k.buf) {
		k.flush()
	}
}

func (k *pipelineKeyHasher) writeU32(v uint32) {
	k.ensure(4)
	binary.LittleEndian.PutUint32(k.buf[k.n:k.n+4], v)
	k.n += 4
}

func (k *pipelineKeyHasher) writeU64(v uint64) {
	k.ensure(8)
	binary.LittleEndian.PutUint64(k.buf[k.n:k.n+8], v)
	k.n += 8
}

func (k *pipelineKeyHasher) writeU8(v uint8) {
	k.ensure(1)
	k.buf[k.n] = v
	k.n++
}

func (k *pipelineKeyHasher) writeBool(b bool) {
	if b {
		k.writeU8(1)
	} else {
		k.writeU8(0)
	}
}

func (k *pipelineKeyHasher) writeRawBytes(p []byte) {
	if len(p) == 0 {
		return
	}
	if k.n+len(p) <= len(k.buf) {
		k.n += copy(k.buf[k.n:], p)
		return
	}
	k.flush()
	_, _ = k.h.Write(p)
}

func (k *pipelineKeyHasher) writeStr(s string) {
	k.writeU32(uint32(len(s)))
	if len(s) == 0 {
		return
	}
	if k.n+len(s) <= len(k.buf) {
		k.n += copy(k.buf[k.n:], s)
		return
	}
	k.flush()
	for len(s) > 0 {
		copied := copy(k.buf[:], s)
		_, _ = k.h.Write(k.buf[:copied])
		s = s[copied:]
	}
}

func (k *pipelineKeyHasher) writeStageIR(ir *shaderir.Program, mod *ShaderModule) {
	var fallbackSource string
	if mod != nil {
		fallbackSource = mod.source
	}
	if ir == nil {
		k.writeU8(0)
		k.writeStr(fallbackSource)
		return
	}
	var raw []byte
	var err error
	if ir == k.cachedIR {
		raw, err = k.cachedIRRaw, k.cachedIRErr
	} else if mod != nil && ir == mod.ir {
		raw, err = mod.marshalDefaultIR()
		k.cachedIR, k.cachedIRRaw, k.cachedIRErr = ir, raw, err
	} else {
		raw, err = shaderir.MarshalProgram(ir)
		k.cachedIR, k.cachedIRRaw, k.cachedIRErr = ir, raw, err
	}
	if err == nil {
		k.writeU8(1)
		k.writeU32(uint32(len(raw)))
		k.writeRawBytes(raw)
		return
	}
	k.writeU8(2)
	k.writeRawBytes(ir.SourceID[:])
	k.writeStr(ir.VertexEntry)
	k.writeStr(ir.FragmentEntry)
	k.writeStr(ir.ComputeEntry)
	k.writeStr(fallbackSource)
}

func (k *pipelineKeyHasher) writeLayouts(layouts []*BindGroupLayout) {
	k.writeU32(uint32(len(layouts)))
	for _, l := range layouts {
		if l == nil {
			k.writeU32(0)
			continue
		}
		k.writeU32(uint32(len(l.entries)))
		for _, e := range l.entries {
			vis := e.Visibility
			if vis == 0 {
				vis = StageAll
			}
			k.writeU32(e.Binding)
			k.writeU8(uint8(vis))
			k.writeU8(uint8(e.Type))
			k.writeBool(e.HasDynamicOffset)
		}
	}
}

func (k *pipelineKeyHasher) sumHex() string {
	k.flush()
	k.h.Sum(k.sum[:0])
	hex.Encode(k.hexBuf[:], k.sum[:])
	return string(k.hexBuf[:])
}

// computePipelineCacheKey derives a deterministic SHA-256 hex digest from the cache and translator version, each stage's shader IR and entry point, bind group layout schemas, vertex layouts, primitive state, depth/stencil state, color targets, sample count, and math precision mode. Runtime handle IDs and pointer addresses are never hashed so keys stay identical across app launches.
func computePipelineCacheKey(desc PipelineDesc, dd driver.GPUPipelineDesc) string {
	k := acquirePipelineKeyHasher()

	k.writeU32(pipelineCacheFormatVersion)
	k.writeStr(currentTranslatorVersion())
	k.writeStageIR(dd.Vertex.IR, desc.Vertex.Module)
	k.writeStr(desc.Vertex.EntryPoint)
	k.writeStageIR(dd.Fragment.IR, desc.Fragment.Module)
	k.writeStr(desc.Fragment.EntryPoint)

	// Bind group layout schemas (not runtime GPUIDs).
	k.writeLayouts(desc.Layouts)

	// Vertex buffer layouts.
	k.writeU32(uint32(len(dd.VertexBuffers)))
	for _, vb := range dd.VertexBuffers {
		k.writeU64(vb.Stride)
		k.writeU8(uint8(vb.StepMode))
		k.writeU32(uint32(len(vb.Attributes)))
		for _, a := range vb.Attributes {
			k.writeU32(a.Location)
			k.writeU64(a.Offset)
			k.writeU8(uint8(a.Format))
		}
	}

	// Primitive state.
	k.writeU8(uint8(dd.Primitive.Topology))
	k.writeU8(uint8(dd.Primitive.FrontFace))
	k.writeU8(uint8(dd.Primitive.CullMode))

	// Depth/stencil state.
	k.writeBool(dd.DepthStencil != nil)
	if dd.DepthStencil != nil {
		k.writeU8(uint8(dd.DepthStencil.Format))
		k.writeBool(dd.DepthStencil.DepthWrite)
		k.writeU8(uint8(dd.DepthStencil.DepthCompare))
		k.writeU32(uint32(dd.DepthStencil.DepthBias))
		k.writeU32(math.Float32bits(dd.DepthStencil.DepthBiasSlopeScale))
		// Stencil state and the bias clamp are hashed only when set, so keys of pipelines without them stay unchanged.
		if desc.DepthStencil != nil && (desc.DepthStencil.usesStencilTest() || dd.DepthStencil.DepthBiasClamp != 0) {
			for _, f := range [2]driver.GPUStencilFaceState{dd.DepthStencil.StencilFront, dd.DepthStencil.StencilBack} {
				k.writeU8(uint8(f.Compare))
				k.writeU8(uint8(f.FailOp))
				k.writeU8(uint8(f.DepthFailOp))
				k.writeU8(uint8(f.PassOp))
			}
			k.writeU32(dd.DepthStencil.StencilReadMask)
			k.writeU32(dd.DepthStencil.StencilWriteMask)
			k.writeU32(math.Float32bits(dd.DepthStencil.DepthBiasClamp))
		}
	}

	// Color targets.
	k.writeU32(uint32(len(dd.Targets)))
	for _, t := range dd.Targets {
		k.writeU8(uint8(t.Format))
		k.writeU8(uint8(t.WriteMask))
		k.writeBool(t.Blend != nil)
		if t.Blend != nil {
			k.writeU8(uint8(t.Blend.Color.SrcFactor))
			k.writeU8(uint8(t.Blend.Color.DstFactor))
			k.writeU8(uint8(t.Blend.Color.Operation))
			k.writeU8(uint8(t.Blend.Alpha.SrcFactor))
			k.writeU8(uint8(t.Blend.Alpha.DstFactor))
			k.writeU8(uint8(t.Blend.Alpha.Operation))
		}
	}

	k.writeU32(uint32(dd.SampleCount))
	// PreciseMath is hashed only when set so keys of default fast-math pipelines stay unchanged.
	if dd.PreciseMath {
		k.writeU8(1)
	}
	out := k.sumHex()
	releasePipelineKeyHasher(k)
	return out
}

// computeComputePipelineCacheKey derives a deterministic SHA-256 hex digest for a compute pipeline from the cache and translator version, compute stage shader IR and entry point, bind group layout schemas, and math precision mode.
func computeComputePipelineCacheKey(desc ComputePipelineDesc, dd driver.GPUComputePipelineDesc) string {
	k := acquirePipelineKeyHasher()
	k.writeU32(pipelineCacheFormatVersion)
	k.writeStr(currentTranslatorVersion())
	k.writeStr("compute")
	k.writeStageIR(dd.Compute.IR, desc.Compute.Module)
	k.writeStr(dd.Compute.EntryPoint)
	k.writeLayouts(desc.Layouts)
	k.writeBool(dd.PreciseMath)
	out := k.sumHex()
	releasePipelineKeyHasher(k)
	return out
}

// compilePipelineArtifactsHook optionally intercepts compilePipelineArtifacts in package-internal tests.
var compilePipelineArtifactsHook func(driver.GPUPipelineDesc) (*driver.GPUPipelineArtifacts, error)

// compileOrLoadPipelineArtifacts returns dd's native shader artifacts from cache, or compiles and stores them. A device that runs the IR itself (runsIR) never reads them, so it gets none and no translator runs: that saves translating every pipeline to each linked backend, and spares it the error of a backend that does not accept dd, such as a ray-query shader in a Linux build that links only GLSL and GLSL ES (#3686, #6027). CheckPipelineLowering reports those errors on request.
func compileOrLoadPipelineArtifacts(cache *PipelineCache, key string, dd driver.GPUPipelineDesc, runsIR bool) (*driver.GPUPipelineArtifacts, error) {
	if runsIR {
		return nil, nil
	}
	if cache != nil {
		if art, ok := cache.lookup(key); ok {
			return art, nil
		}
	}
	compileFn := compilePipelineArtifacts
	if compilePipelineArtifactsHook != nil {
		compileFn = compilePipelineArtifactsHook
	}
	art, err := compileFn(dd)
	if err != nil {
		return nil, err
	}
	if cache != nil {
		cache.store(key, dd.Label, art)
	}
	return art, nil
}
