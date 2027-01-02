package shaderir_test

import (
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// Pipelines share a Program, so dropping its dead code leaves it as it was, and one without any is returned itself.
func TestWithoutDeadCodeSharesAndKeepsTheProgram(t *testing.T) {
	boolean := func(v bool) shaderir.Expr {
		return shaderir.Expr{Type: shaderir.NumberExpr, Const: shaderir.MakeBool(v)}
	}
	call := func(f int) shaderir.Stmt {
		return shaderir.Stmt{Type: shaderir.ExprStmt, Exprs: []shaderir.Expr{{Type: shaderir.Call, Exprs: []shaderir.Expr{{Type: shaderir.FunctionExpr, Index: f}}}}}
	}
	block := func(stmts ...shaderir.Stmt) *shaderir.Block { return &shaderir.Block{Stmts: stmts} }
	program := func(cond bool) *shaderir.Program {
		return &shaderir.Program{
			Funcs: []shaderir.Func{
				{Index: 0, Block: block(shaderir.Stmt{Type: shaderir.If, Exprs: []shaderir.Expr{boolean(cond)}, Blocks: []*shaderir.Block{block(call(1))}})},
				{Index: 1, Block: block(shaderir.Stmt{Type: shaderir.Return})},
				{Index: 2, Block: block(shaderir.Stmt{Type: shaderir.Return})},
			},
			ComputeFunc: shaderir.ComputeFunc{Block: block(call(0))},
		}
	}

	p := program(false)
	live := p.WithoutDeadCode()
	if !reflect.DeepEqual(p, program(false)) {
		t.Error("the program itself changed")
	}
	if len(live.Funcs) != 1 || live.Funcs[0].Index != 0 || len(live.Funcs[0].Block.Stmts) != 0 {
		t.Errorf("functions = %+v, want function 0 with nothing in it", live.Funcs)
	}
	if again := live.WithoutDeadCode(); again != live {
		t.Error("a program without dead code is copied")
	}
	if live := program(true).WithoutDeadCode(); len(live.Funcs) != 2 || live.Funcs[1].Index != 1 {
		t.Errorf("functions = %+v, want 0 and 1", live.Funcs)
	}

	library := &shaderir.Program{Funcs: p.Funcs[1:]}
	if library.WithoutDeadCode() != library {
		t.Error("functions without an entry point are dropped")
	}
}
