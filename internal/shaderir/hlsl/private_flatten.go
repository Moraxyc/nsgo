package hlsl

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// structContainsArray reports whether t is a struct that directly or
// transitively contains an array field through nested struct fields.
//
// FXC (D3DCompile SM 5.0) refuses to emit dynamic indexed stores into an array
// member of a struct variable inside a loop, forcing loop unrolling and failing
// with X3511 (#4735). Flattening var<private> structs that match this predicate
// into separate static variables/arrays allows FXC to index the arrays directly.
// Top-level static arrays of structs are left intact because FXC already lowers
// them to indexable temporaries.
func structContainsArray(t shaderir.Type) bool {
	if t.Main != shaderir.Struct {
		return false
	}
	for _, field := range t.Sub {
		if field.Main == shaderir.Array || structContainsArray(field) {
			return true
		}
	}
	return false
}

type flatPrivLeaf struct {
	name string
	typ  shaderir.Type
}

// collectFlatPrivLeaves appends the flattened static variable leaves for a
// private variable rooted at prefix. Non-flattened structs and arrays stop
// recursion and become single leaves.
func collectFlatPrivLeaves(prefix string, t shaderir.Type, out *[]flatPrivLeaf) {
	if !structContainsArray(t) {
		*out = append(*out, flatPrivLeaf{name: prefix, typ: t})
		return
	}
	for i, field := range t.Sub {
		collectFlatPrivLeaves(fmt.Sprintf("%s_M%d", prefix, i), field, out)
	}
}

// flatPrivRef represents an expression rooted at a flattened var<private>
// struct. When virtual is true, typ is still a flattened struct (not a real
// HLSL variable) and reads/writes go through synthesized __read_/__write_
// helpers. When virtual is false, prefix names a real static leaf variable.
type flatPrivRef struct {
	prefix  string
	typ     shaderir.Type
	virtual bool
}

func resolveFlatPriv(p *shaderir.Program, e shaderir.Expr) (flatPrivRef, bool) {
	if len(p.Privates) == 0 {
		return flatPrivRef{}, false
	}
	switch e.Type {
	case shaderir.PrivateVariable:
		if e.Index >= 0 && e.Index < len(p.Privates) && structContainsArray(p.Privates[e.Index]) {
			return flatPrivRef{
				prefix:  fmt.Sprintf("P%d", e.Index),
				typ:     p.Privates[e.Index],
				virtual: true,
			}, true
		}
	case shaderir.FieldSelector:
		if len(e.Exprs) >= 2 && e.Exprs[1].Type == shaderir.StructMember {
			base, ok := resolveFlatPriv(p, e.Exprs[0])
			if ok && base.virtual {
				idx := e.Exprs[1].Index
				if idx >= 0 && idx < len(base.typ.Sub) {
					fieldT := base.typ.Sub[idx]
					return flatPrivRef{
						prefix:  fmt.Sprintf("%s_M%d", base.prefix, idx),
						typ:     fieldT,
						virtual: structContainsArray(fieldT),
					}, true
				}
			}
		}
	}
	return flatPrivRef{}, false
}
