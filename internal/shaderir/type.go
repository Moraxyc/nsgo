// Copyright 2020 The Ebiten Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Modified by the MyGo contributors: uint and uvecN.

package shaderir

import (
	"fmt"
	"strconv"
	"strings"
)

type Type struct {
	Main       BasicType
	Sub        []Type
	Length     int
	FieldNames []string
}

func (t Type) Equal(rhs *Type) bool {
	if t.Main != rhs.Main {
		return false
	}
	if t.Length != rhs.Length {
		return false
	}
	if len(t.Sub) != len(rhs.Sub) {
		return false
	}
	for i, s := range t.Sub {
		if !s.Equal(&rhs.Sub[i]) {
			return false
		}
	}
	return true
}

func (t Type) String() string {
	switch t.Main {
	case None:
		return "none"
	case Bool:
		return "bool"
	case Int:
		return "int"
	case Float:
		return "float"
	case Vec2:
		return "vec2"
	case Vec3:
		return "vec3"
	case Vec4:
		return "vec4"
	case IVec2:
		return "ivec2"
	case IVec3:
		return "ivec3"
	case IVec4:
		return "ivec4"
	case Mat2:
		return "mat2"
	case Mat3:
		return "mat3"
	case Mat4:
		return "mat4"
	case Mat2x3:
		return "mat2x3"
	case Mat2x4:
		return "mat2x4"
	case Mat3x2:
		return "mat3x2"
	case Mat3x4:
		return "mat3x4"
	case Mat4x2:
		return "mat4x2"
	case Mat4x3:
		return "mat4x3"
	case Uint:
		return "uint"
	case UVec2:
		return "uvec2"
	case UVec3:
		return "uvec3"
	case UVec4:
		return "uvec4"
	case Texture:
		return "texture"
	case Texture2D:
		return "texture2d"
	case Texture3D:
		return "texture3d"
	case TextureCube:
		return "texturecube"
	case Texture2DArray:
		return "texture2darray"
	case TextureDepth2D:
		return "texturedepth2d"
	case TextureMultisampled2D:
		return "texturemultisampled2d"
	case TextureStorage2D:
		return "texturestorage2d"
	case TextureStorage3D:
		return "texturestorage3d"
	case Sampler:
		return "sampler"
	case SamplerComparison:
		return "samplercomparison"
	case AtomicInt:
		return "atomic<int>"
	case AtomicUint:
		return "atomic<uint>"
	case AccelerationStructure:
		return "acceleration_structure"
	case RayQuery:
		return "ray_query"
	case PtrFunction:
		if len(t.Sub) > 0 {
			return "ptr<function," + t.Sub[0].String() + ">"
		}
		return "ptr<function>"
	case PtrPrivate:
		if len(t.Sub) > 0 {
			return "ptr<private," + t.Sub[0].String() + ">"
		}
		return "ptr<private>"
	case Array:
		if t.Length == 0 {
			return "[]" + t.Sub[0].String()
		}
		return "[" + strconv.Itoa(t.Length) + "]" + t.Sub[0].String()
	case Struct:
		var b strings.Builder
		b.Grow(8 + len(t.Sub)*6)
		t.writeString(&b)
		return b.String()
	default:
		return fmt.Sprintf("?(unknown type: %d)", t.Main)
	}
}

func (t Type) writeString(b *strings.Builder) {
	switch t.Main {
	case PtrFunction:
		b.WriteString("ptr<function")
		if len(t.Sub) > 0 {
			b.WriteByte(',')
			t.Sub[0].writeString(b)
		}
		b.WriteByte('>')
	case PtrPrivate:
		b.WriteString("ptr<private")
		if len(t.Sub) > 0 {
			b.WriteByte(',')
			t.Sub[0].writeString(b)
		}
		b.WriteByte('>')
	case Array:
		b.WriteByte('[')
		if t.Length != 0 {
			var buf [20]byte
			b.Write(strconv.AppendInt(buf[:0], int64(t.Length), 10))
		}
		b.WriteByte(']')
		t.Sub[0].writeString(b)
	case Struct:
		b.WriteString("struct{")
		for i := range t.Sub {
			if i > 0 {
				b.WriteByte(',')
			}
			t.Sub[i].writeString(b)
		}
		b.WriteByte('}')
	default:
		b.WriteString(t.String())
	}
}

func (t Type) DwordCount() int {
	switch t.Main {
	case Bool:
		// The size of a bool varies by the shader language, but use 1 for simplicity.
		return 1
	case Int:
		return 1
	case Float:
		return 1
	case Vec2:
		return 2
	case Vec3:
		return 3
	case Vec4:
		return 4
	case IVec2:
		return 2
	case IVec3:
		return 3
	case IVec4:
		return 4
	case Mat2:
		return 4
	case Mat2x3, Mat3x2:
		return 6
	case Mat2x4, Mat4x2:
		return 8
	case Mat3:
		return 9
	case Mat3x4, Mat4x3:
		return 12
	case Mat4:
		return 16
	case Uint:
		return 1
	case AtomicInt, AtomicUint:
		return 1
	case UVec2:
		return 2
	case UVec3:
		return 3
	case UVec4:
		return 4
	case Array:
		return t.Length * t.Sub[0].DwordCount()
	case Struct:
		n := 0
		for _, sub := range t.Sub {
			c := sub.DwordCount()
			if c < 0 {
				return -1
			}
			n += c
		}
		return n
	default:
		return -1
	}
}

func (t Type) IsFloatVector() bool {
	switch t.Main {
	case Vec2, Vec3, Vec4:
		return true
	}
	return false
}

func (t Type) IsIntVector() bool {
	switch t.Main {
	case IVec2, IVec3, IVec4:
		return true
	}
	return false
}

// IsUintVector reports whether t is uvec2, uvec3 or uvec4.
func (t Type) IsUintVector() bool {
	switch t.Main {
	case UVec2, UVec3, UVec4:
		return true
	}
	return false
}

// IsIntegerVector reports whether t is a vector of int or uint.
func (t Type) IsIntegerVector() bool { return t.IsIntVector() || t.IsUintVector() }

// IsInteger reports whether t is int, uint, or a vector of either.
func (t Type) IsInteger() bool {
	return t.Main == Int || t.Main == Uint || t.IsIntegerVector()
}

// Scalar returns the type of t's components: float for a float vector or
// a matrix, int or uint for an integer vector, and t's own for a scalar.
func (t Type) Scalar() BasicType {
	switch t.Main {
	case Vec2, Vec3, Vec4, Mat2, Mat3, Mat4, Mat2x3, Mat2x4, Mat3x2, Mat3x4, Mat4x2, Mat4x3:
		return Float
	case IVec2, IVec3, IVec4:
		return Int
	case UVec2, UVec3, UVec4:
		return Uint
	}
	return t.Main
}

// VectorOf returns the vector of n components of type scalar, or scalar
// itself for n 1.
func VectorOf(scalar BasicType, n int) BasicType {
	if n == 1 {
		return scalar
	}
	var v [3]BasicType
	switch scalar {
	case Float:
		v = [3]BasicType{Vec2, Vec3, Vec4}
	case Int:
		v = [3]BasicType{IVec2, IVec3, IVec4}
	case Uint:
		v = [3]BasicType{UVec2, UVec3, UVec4}
	case Bool:
		return None
	}
	if n < 2 || n > 4 {
		return None
	}
	return v[n-2]
}

func (t Type) VectorElementCount() int {
	switch t.Main {
	case UVec2:
		return 2
	case UVec3:
		return 3
	case UVec4:
		return 4
	case Vec2:
		return 2
	case Vec3:
		return 3
	case Vec4:
		return 4
	case IVec2:
		return 2
	case IVec3:
		return 3
	case IVec4:
		return 4
	default:
		return -1
	}
}

func (t Type) IsMatrix() bool {
	switch t.Main {
	case Mat2, Mat3, Mat4, Mat2x3, Mat2x4, Mat3x2, Mat3x4, Mat4x2, Mat4x3:
		return true
	}
	return false
}

func (t Type) MatrixCols() int {
	switch t.Main {
	case Mat2, Mat2x3, Mat2x4:
		return 2
	case Mat3, Mat3x2, Mat3x4:
		return 3
	case Mat4, Mat4x2, Mat4x3:
		return 4
	default:
		return -1
	}
}

func (t Type) MatrixRows() int {
	switch t.Main {
	case Mat2, Mat3x2, Mat4x2:
		return 2
	case Mat3, Mat2x3, Mat4x3:
		return 3
	case Mat4, Mat2x4, Mat3x4:
		return 4
	default:
		return -1
	}
}

// MatrixOf returns the BasicType of a cols x rows float matrix.
func MatrixOf(cols, rows int) BasicType {
	switch cols {
	case 2:
		switch rows {
		case 2:
			return Mat2
		case 3:
			return Mat2x3
		case 4:
			return Mat2x4
		}
	case 3:
		switch rows {
		case 2:
			return Mat3x2
		case 3:
			return Mat3
		case 4:
			return Mat3x4
		}
	case 4:
		switch rows {
		case 2:
			return Mat4x2
		case 3:
			return Mat4x3
		case 4:
			return Mat4
		}
	}
	return None
}

func (t Type) MatrixSize() int {
	switch t.Main {
	case Mat2:
		return 2
	case Mat3:
		return 3
	case Mat4:
		return 4
	default:
		return -1
	}
}

func (t Type) IsTexture() bool {
	switch t.Main {
	case Texture, Texture2D, Texture3D, TextureCube, Texture2DArray, TextureDepth2D, TextureMultisampled2D, TextureStorage2D, TextureStorage3D:
		return true
	}
	return false
}

func (t Type) IsSampler() bool {
	return t.Main == Sampler || t.Main == SamplerComparison
}

// IsAtomic reports whether t is atomic<i32> or atomic<u32>.
func (t Type) IsAtomic() bool {
	return t.Main == AtomicInt || t.Main == AtomicUint
}

// IsPtr reports whether t is a pointer parameter type (PtrFunction or PtrPrivate).
func (t Type) IsPtr() bool {
	return t.Main == PtrFunction || t.Main == PtrPrivate
}

// Deref returns the pointee type when t is a pointer type, or t itself otherwise.
func (t Type) Deref() Type {
	if t.IsPtr() && len(t.Sub) > 0 {
		return t.Sub[0]
	}
	return t
}

// AtomicScalar returns Int for AtomicInt, Uint for AtomicUint, or None otherwise.
func (t Type) AtomicScalar() BasicType {
	switch t.Main {
	case AtomicInt:
		return Int
	case AtomicUint:
		return Uint
	default:
		return None
	}
}

// RayDescType returns the IR struct type of WGSL's RayDesc, the ray that
// rayQueryInitialize casts: flags, cull_mask, t_min, t_max, origin and dir.
func RayDescType() Type {
	return Type{
		Main:       Struct,
		Sub:        []Type{{Main: Uint}, {Main: Uint}, {Main: Float}, {Main: Float}, {Main: Vec3}, {Main: Vec3}},
		FieldNames: []string{"flags", "cull_mask", "t_min", "t_max", "origin", "dir"},
	}
}

// RayIntersectionType returns the IR struct type of WGSL's RayIntersection,
// which rayQueryGetCommittedIntersection and rayQueryGetCandidateIntersection
// return. The fields' indices are the RayIntersection* constants.
func RayIntersectionType() Type {
	return Type{
		Main: Struct,
		Sub: []Type{
			{Main: Uint}, {Main: Float}, {Main: Uint}, {Main: Uint}, {Main: Uint}, {Main: Uint}, {Main: Uint},
			{Main: Vec2}, {Main: Bool}, {Main: Mat4x3}, {Main: Mat4x3},
		},
		FieldNames: []string{
			"kind", "t", "instance_custom_data", "instance_index", "sbt_record_offset", "geometry_index", "primitive_index",
			"barycentrics", "front_face", "object_to_world", "world_to_object",
		},
	}
}

// The fields of [RayIntersectionType] by index.
const (
	RayIntersectionKind = iota
	RayIntersectionT
	RayIntersectionInstanceCustomData
	RayIntersectionInstanceIndex
	RayIntersectionSBTRecordOffset
	RayIntersectionGeometryIndex
	RayIntersectionPrimitiveIndex
	RayIntersectionBarycentrics
	RayIntersectionFrontFace
	RayIntersectionObjectToWorld
	RayIntersectionWorldToObject
)

// AtomicCompareExchangeResultType returns the IR struct type for WGSL's
// __atomic_compare_exchange_result<T> ({old_value: T, exchanged: bool}).
func AtomicCompareExchangeResultType(scalar BasicType) Type {
	return Type{
		Main:       Struct,
		Sub:        []Type{{Main: scalar}, {Main: Bool}},
		FieldNames: []string{"old_value", "exchanged"},
	}
}

type BasicType int

const (
	None BasicType = iota
	Bool
	Int
	Float
	Vec2
	Vec3
	Vec4
	IVec2
	IVec3
	IVec4
	Mat2
	Mat3
	Mat4
	Texture
	Array
	Struct

	// Added by MyGo, after Ebitengine's types.
	Uint
	UVec2
	UVec3
	UVec4
	// Added by NSGo for 3D GPU pipelines (docs/architecture/gpu.md).
	Mat2x3
	Mat2x4
	Mat3x2
	Mat3x4
	Mat4x2
	Mat4x3
	Texture2D
	Texture3D
	TextureCube
	Texture2DArray
	TextureDepth2D
	TextureMultisampled2D
	TextureStorage2D
	Sampler
	SamplerComparison
	AtomicInt
	AtomicUint
	PtrFunction
	PtrPrivate
	// AccelerationStructure is a top-level acceleration structure binding
	// (WGSL acceleration_structure), and RayQuery a ray query's state
	// (WGSL ray_query), which only a function's var holds.
	AccelerationStructure
	RayQuery
	// TextureStorage3D is a texture_storage_3d binding, appended so encoded IR keeps the values above.
	TextureStorage3D
)

func blockContainsTarget(cur, target *Block) bool {
	if cur == target {
		return true
	}
	for i := range cur.Stmts {
		for _, b := range cur.Stmts[i].Blocks {
			if blockContainsTarget(b, target) {
				return true
			}
		}
	}
	return false
}

func descendantLocalVarAt(block, target *Block, idx int) (Type, bool, bool) {
	if block == target {
		if idx >= 0 && idx < len(block.LocalVars) {
			return block.LocalVars[idx], true, true
		}
		return Type{}, true, false
	}
	for i := range block.Stmts {
		for _, b := range block.Stmts[i].Blocks {
			n := b.LocalVarIndexOffset - block.LocalVarIndexOffset
			if idx < n {
				if blockContainsTarget(b, target) {
					if idx >= 0 && idx < len(block.LocalVars) {
						return block.LocalVars[idx], true, true
					}
					return Type{}, true, false
				}
				continue
			}
			if t, foundTarget, ok := descendantLocalVarAt(b, target, idx-n); foundTarget {
				return t, true, ok
			}
		}
	}
	return Type{}, false, false
}

func localVariableType(p *Program, topBlock, block *Block, absidx int) Type {
	rem := absidx
	for i := range p.Funcs {
		f := &p.Funcs[i]
		if f.Block == topBlock {
			if rem < len(f.InParams) {
				return f.InParams[rem]
			}
			rem -= len(f.InParams)
			if rem < len(f.OutParams) {
				return f.OutParams[rem]
			}
			rem -= len(f.OutParams)
			break
		}
	}
	if t, _, ok := descendantLocalVarAt(topBlock, block, rem); ok {
		return t
	}
	var ts []Type
	for i := range p.Funcs {
		if p.Funcs[i].Block == topBlock {
			ts = append(ts, p.Funcs[i].InParams...)
			ts = append(ts, p.Funcs[i].OutParams...)
			break
		}
	}
	return ts[absidx]
}

func (p *Program) LocalVariableType(topBlock, block *Block, idx int) Type {
	switch topBlock {
	case p.VertexFunc.Block:
		na := len(p.Attributes)
		nv := len(p.Varyings)
		switch {
		case idx < na:
			return p.Attributes[idx]
		case idx == na:
			return Type{Main: Vec4}
		case idx < na+nv+1:
			return p.Varyings[idx-na-1]
		default:
			return localVariableType(p, topBlock, block, idx-(na+nv+1))
		}
	case p.FragmentFunc.Block:
		nv := len(p.Varyings)
		switch {
		case idx == 0:
			return Type{Main: Vec4}
		case idx < nv+1:
			return p.Varyings[idx-1]
		default:
			return localVariableType(p, topBlock, block, idx-(nv+1))
		}
	default:
		return localVariableType(p, topBlock, block, idx)
	}
}
