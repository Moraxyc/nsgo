package shader

import (
	gconstant "go/constant"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// draftExpr is a shaderir.Expr as the compiler works on it: its constants are exact, to be folded and checked for their range. finish emits it.
type draftExpr struct {
	Type         shaderir.ExprType
	Exprs        []draftExpr
	Const        gconstant.Value
	BuiltinFunc  shaderir.BuiltinFunc
	Swizzling    string
	SwizzlingSet shaderir.SwizzlingSet
	Index        int
	Op           shaderir.Op
	Unsigned     bool
	Untyped      bool
}

// draftStmt is a shaderir.Stmt whose expressions and constants are drafts. Its blocks are finished.
type draftStmt struct {
	Type        shaderir.StmtType
	Exprs       []draftExpr
	Blocks      []*shaderir.Block
	ForVarType  shaderir.Type
	ForVarIndex int
	ForInit     gconstant.Value
	ForEnd      gconstant.Value
	ForOp       shaderir.Op
	ForDelta    gconstant.Value
	InitIndex   int
}

func (e *draftExpr) ir() shaderir.Expr {
	return shaderir.Expr{
		Type:         e.Type,
		Exprs:        irExprs(e.Exprs),
		Const:        irConst(e.Const),
		BuiltinFunc:  e.BuiltinFunc,
		Swizzling:    e.Swizzling,
		SwizzlingSet: e.SwizzlingSet,
		Index:        e.Index,
		Op:           e.Op,
		Unsigned:     e.Unsigned,
		Untyped:      e.Untyped,
	}
}

func irExprs(es []draftExpr) []shaderir.Expr {
	if es == nil {
		return nil
	}
	out := make([]shaderir.Expr, len(es))
	for i := range es {
		out[i] = es[i].ir()
	}
	return out
}

func irStmts(ss []draftStmt) []shaderir.Stmt {
	out := make([]shaderir.Stmt, len(ss))
	for i := range ss {
		s := &ss[i]
		out[i] = shaderir.Stmt{
			Type:        s.Type,
			Exprs:       irExprs(s.Exprs),
			Blocks:      s.Blocks,
			ForVarType:  s.ForVarType,
			ForVarIndex: s.ForVarIndex,
			ForInit:     irConst(s.ForInit),
			ForEnd:      irConst(s.ForEnd),
			ForOp:       s.ForOp,
			ForDelta:    irConst(s.ForDelta),
			InitIndex:   s.InitIndex,
		}
	}
	return out
}

// irConst returns v as programs hold it: a float rounded to a float64. An integer no int64 holds keeps only its kind, which is enough for finish to refuse it.
func irConst(v gconstant.Value) shaderir.Const {
	if v == nil {
		return shaderir.Const{}
	}
	switch v.Kind() {
	case gconstant.Bool:
		return shaderir.MakeBool(gconstant.BoolVal(v))
	case gconstant.Int:
		x, _ := gconstant.Int64Val(v)
		return shaderir.MakeInt64(x)
	case gconstant.Float:
		x, _ := gconstant.Float64Val(v)
		return shaderir.MakeFloat64(x)
	}
	return shaderir.Const{}
}
