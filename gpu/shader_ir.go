//go:build !nsgo_noshader

package gpu

import (
	"fmt"
	"slices"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// ShaderModule is a portable compiled WGSL or Kage shader module ready to be attached to one or more Pipelines or ComputePipelines.
type ShaderModule struct {
	label           string
	ir              *shaderir.Program
	vertexEntries   []string
	fragmentEntries []string
	computeEntries  []string
	selectEntries   func(vertex, fragment, compute string) (*shaderir.Program, error)
	source          string
	marshalOnce     sync.Once
	marshaledIR     []byte
	marshaledIRErr  error
}

func (m *ShaderModule) marshalDefaultIR() ([]byte, error) {
	m.marshalOnce.Do(func() {
		m.marshaledIR, m.marshaledIRErr = shaderir.MarshalProgram(m.ir)
	})
	return m.marshaledIR, m.marshaledIRErr
}

// Label returns the shader module's debug label (always empty in release builds).
func (m *ShaderModule) Label() string {
	if m == nil {
		return ""
	}
	return m.label
}

// HasVertexEntry reports whether m defines a @vertex entry point named name
// (or any vertex entry point when name is empty).
func (m *ShaderModule) HasVertexEntry(name string) bool {
	if m == nil || m.ir == nil || m.ir.VertexFunc.Block == nil {
		return false
	}
	if name == "" {
		return true
	}
	return slices.Contains(m.vertexEntries, name) || m.ir.VertexEntry == name
}

// HasFragmentEntry reports whether m defines a @fragment entry point named name
// (or any fragment entry point when name is empty).
func (m *ShaderModule) HasFragmentEntry(name string) bool {
	if m == nil || m.ir == nil || m.ir.FragmentFunc.Block == nil {
		return false
	}
	if name == "" {
		return true
	}
	return slices.Contains(m.fragmentEntries, name) || m.ir.FragmentEntry == name
}

// HasComputeEntry reports whether m defines a @compute entry point named name (or any compute entry point when name is empty).
func (m *ShaderModule) HasComputeEntry(name string) bool {
	if m == nil || m.ir == nil || m.ir.ComputeFunc.Block == nil {
		return false
	}
	if name == "" {
		return true
	}
	return slices.Contains(m.computeEntries, name) || m.ir.ComputeEntry == name
}

// WorkgroupSize returns the @workgroup_size(X, Y, Z) of m's first compute
// entry point, or [0, 0, 0] if m has no compute entry point.
func (m *ShaderModule) WorkgroupSize() [3]uint32 {
	if m == nil || m.ir == nil {
		return [3]uint32{}
	}
	return m.ir.ComputeFunc.WorkgroupSize
}

// LoadShaderIR decodes precompiled shader IR written by `nsgo shader`
// (from WGSL pipeline or Kage fragment source) without linking a shader source
// compiler.
func LoadShaderIR(data []byte) (*ShaderModule, error) {
	s, err := shaderir.UnmarshalShader(data)
	if err != nil {
		return nil, Error{Code: ErrShaderCompile, Message: err.Error(), Cause: err}
	}
	switch s.Kind {
	case shaderir.KindFragmentKage:
		return &ShaderModule{
			ir:              s.Program,
			fragmentEntries: []string{"Fragment"},
		}, nil
	case shaderir.KindPipeline:
		m := &ShaderModule{
			ir:              s.Program,
			vertexEntries:   s.VertexEntries,
			fragmentEntries: s.FragmentEntries,
			computeEntries:  s.ComputeEntries,
		}
		if len(s.Variants) > 0 || len(s.VertexEntries) > 1 || len(s.FragmentEntries) > 1 || len(s.ComputeEntries) > 1 {
			m.selectEntries = precompiledEntrySelector(s)
		}
		return m, nil
	default:
		return nil, Error{Code: ErrShaderCompile, Message: fmt.Sprintf("shader IR kind %d is not a GPU shader module", s.Kind)}
	}
}

// MustLoadShaderIR is like [LoadShaderIR] but panics if decoding fails.
func MustLoadShaderIR(data []byte) *ShaderModule {
	m, err := LoadShaderIR(data)
	if err != nil {
		panic(err)
	}
	return m
}

func precompiledEntrySelector(s *shaderir.CompiledShader) func(vertex, fragment, compute string) (*shaderir.Program, error) {
	return func(vertex, fragment, compute string) (*shaderir.Program, error) {
		for _, v := range s.Variants {
			if v.Vertex == vertex && v.Fragment == fragment && v.Compute == compute {
				return v.Program, nil
			}
		}
		if (vertex == "" || vertex == s.Program.VertexEntry) &&
			(fragment == "" || fragment == s.Program.FragmentEntry) &&
			(compute == "" || compute == s.Program.ComputeEntry) {
			return s.Program, nil
		}
		return nil, fmt.Errorf("precompiled shader IR has no entry selection (%q, %q, %q)", vertex, fragment, compute)
	}
}
