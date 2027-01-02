package wgsl

import (
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// Uniformity analysis following WGSL §15.2.
//
// Each function is analyzed into a directed dependency graph where an edge
// u -> v means "for u to be uniform, v must be uniform" (equivalently, if v
// may be non-uniform then u may be non-uniform). A synchronization barrier,
// screen-space derivative, or implicit-LOD texture sample adds a requirement
// site referencing the current control-flow node. If any requirement site can
// reach nodeMayBeNonUniform, shader compilation fails at that call's source
// position.
//
// Helper functions are summarized once in post-order (callees before callers,
// acyclic because recursion is rejected first) as dependencies on entry control
// flow, parameter values, pointer parameter contents, and module-scope
// var<private> variables, so callers instantiate them precisely without
// exponential blowup on diamond call graphs.

type uNode int32

const (
	nodeUnset           uNode = -1
	nodeUniform         uNode = 0
	nodeMayBeNonUniform uNode = 1
	nodeCFStart         uNode = 2
)

type uEdge struct {
	to   uNode
	next int32
}

// uGraph is a function's uniformity dependency graph stored as a flat linked
// adjacency list to avoid per-node slice allocations.
type uGraph struct {
	head  []int32
	edges []uEdge
}

func newUGraph() uGraph {
	// Reserve nodeUniform (0), nodeMayBeNonUniform (1), nodeCFStart (2).
	head := make([]int32, 3, 32)
	head[0], head[1], head[2] = -1, -1, -1
	return uGraph{
		head:  head,
		edges: make([]uEdge, 0, 64),
	}
}

func (g *uGraph) numNodes() int { return len(g.head) }

func (g *uGraph) newNode() uNode {
	id := uNode(len(g.head))
	g.head = append(g.head, -1)
	return id
}

func (g *uGraph) addEdge(from, to uNode) {
	if from == nodeUniform || from == nodeMayBeNonUniform || to == nodeUniform || from == to {
		return
	}
	for e := g.head[from]; e >= 0; e = g.edges[e].next {
		if g.edges[e].to == to {
			return
		}
	}
	idx := int32(len(g.edges))
	g.edges = append(g.edges, uEdge{to: to, next: g.head[from]})
	g.head[from] = idx
}

func (g *uGraph) join2(a, b uNode) uNode {
	if a == nodeMayBeNonUniform || b == nodeMayBeNonUniform {
		return nodeMayBeNonUniform
	}
	if a == nodeUniform {
		return b
	}
	if b == nodeUniform || a == b {
		return a
	}
	m := g.newNode()
	g.addEdge(m, a)
	g.addEdge(m, b)
	return m
}

func (g *uGraph) join3(a, b, c uNode) uNode {
	return g.join2(g.join2(a, b), c)
}

func (g *uGraph) join4(a, b, c, d uNode) uNode {
	return g.join2(g.join2(a, b), g.join2(c, d))
}

// joinSlice returns a node that depends on every node in nodes.
func (g *uGraph) joinSlice(nodes []uNode) uNode {
	var first uNode
	count := 0
	for _, n := range nodes {
		if n == nodeMayBeNonUniform {
			return nodeMayBeNonUniform
		}
		if n == nodeUniform {
			continue
		}
		if count == 0 {
			first = n
			count = 1
		} else if n != first {
			count++
		}
	}
	if count == 0 {
		return nodeUniform
	}
	if count == 1 {
		return first
	}
	m := g.newNode()
	for _, n := range nodes {
		if n != nodeUniform {
			g.addEdge(m, n)
		}
	}
	return m
}

// uRevGraph is the transposed adjacency list (v -> all u that depend on v)
// stored in compressed sparse row format.
type uRevGraph struct {
	off  []int32
	data []uNode
}

func (g *uGraph) reverseEdges() uRevGraph {
	n := len(g.head)
	off := make([]int32, n+1)
	for u := range n {
		for e := g.head[u]; e >= 0; e = g.edges[e].next {
			off[g.edges[e].to+1]++
		}
	}
	for i := 1; i <= n; i++ {
		off[i] += off[i-1]
	}
	data := make([]uNode, off[n])
	cur := make([]int32, n)
	copy(cur, off[:n])
	for u := range n {
		for e := g.head[u]; e >= 0; e = g.edges[e].next {
			v := g.edges[e].to
			data[cur[v]] = uNode(u)
			cur[v]++
		}
	}
	return uRevGraph{off: off, data: data}
}

func (r *uRevGraph) hasIncoming(n uNode) bool {
	return r.off[n] < r.off[n+1]
}

// affectedBy returns a bitmap of every node u that has a directed path u ->* start.
func affectedBy(rev *uRevGraph, start uNode, queue []uNode) ([]bool, []uNode) {
	vis := make([]bool, len(rev.off)-1)
	vis[start] = true
	queue = append(queue[:0], start)
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		for _, next := range rev.data[rev.off[cur]:rev.off[cur+1]] {
			if !vis[next] {
				vis[next] = true
				queue = append(queue, next)
			}
		}
	}
	return vis, queue
}

// markAffectedBit sets bit on aff[u] for every node u with a directed path u ->* start.
func markAffectedBit(rev *uRevGraph, start uNode, bit uint64, aff []uint64, queue []uNode) []uNode {
	aff[start] |= bit
	queue = append(queue[:0], start)
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		for _, next := range rev.data[rev.off[cur]:rev.off[cur+1]] {
			if aff[next]&bit == 0 {
				aff[next] |= bit
				queue = append(queue, next)
			}
		}
	}
	return queue
}

// uDepSet describes which function inputs a summarized value, variable, or
// requirement depends on.
type uDepSet struct {
	nonUniform    bool
	cfStart       bool
	paramVal      []int
	paramContents []int
	privIn        []int
}

type uSummaryReq struct {
	name   string
	pos    int
	callee string
	deps   uDepSet
}

type uPtrOut struct {
	written bool
	deps    uDepSet
}

// fnUniformity is the reusable uniformity summary of a helper function.
type fnUniformity struct {
	reqs    []uSummaryReq
	retDeps uDepSet
	ptrOut  []uPtrOut
	privOut map[int]uDepSet
}

type uReqKey struct {
	pos    int
	name   string
	callee string
}

type uReq struct {
	node   uNode
	name   string
	pos    int
	callee string
}

type varID int32

const noVar varID = -1

type uSymKind uint8

const (
	uSymVal uSymKind = iota
	uSymVar
	uSymPtr
)

type uSym struct {
	kind          uSymKind
	node          uNode // value node for uSymVal, or pointer-address node for uSymPtr
	vid           varID // variable ID for uSymVar, or target varID for uSymPtr (noVar if non-tracked memory)
	partial       bool  // for uSymPtr: points to a sub-element/member of target
	nonUniformMem bool  // for uSymPtr: points to workgroup or read_write storage memory
	rwStorageTex  bool  // for uSymVal: handle is a read_write storage texture
}

type uScopeEntry struct {
	name string
	sym  uSym
}

type uPathExit struct {
	cf   uNode
	vars []uNode
}

type uLoopTarget struct {
	isSwitch  bool
	breaks    []uPathExit
	continues []uPathExit
}

type uAnalyzer struct {
	c         *checker
	fn        *fnInfo
	isEntry   bool
	g         uGraph
	cf        uNode
	vars      []uNode
	nextVarID varID

	scopeEntries []uScopeEntry
	scopeMarks   []int
	scopeBuf     [16]uScopeEntry
	markBuf      [8]int

	// Mapping of module-scope var<private> index -> varID and initial node.
	privVarIDs  []varID
	privInNodes []uNode

	// Helper parameter tracking.
	paramValNodes      []uNode
	paramContentsNodes []uNode
	paramPtrVarIDs     []varID

	// Exit tracking for helper summaries.
	retNode    uNode
	returnVars [][]uNode

	// Active loop/switch targets for break and continue.
	targets []*uLoopTarget

	// Deduplicated requirement sites in deterministic source/encounter order.
	reqs   []uReq
	reqIdx map[uReqKey]int
}

func newUAnalyzer(c *checker, fn *fnInfo, isEntry bool) *uAnalyzer {
	a := &uAnalyzer{
		c:       c,
		fn:      fn,
		isEntry: isEntry,
		g:       newUGraph(),
		cf:      nodeCFStart,
	}
	a.scopeEntries = a.scopeBuf[:0]
	a.scopeMarks = a.markBuf[:0]
	numPriv := len(c.prog.Privates)
	if numPriv > 0 {
		a.privVarIDs = make([]varID, numPriv)
		a.privInNodes = make([]uNode, numPriv)
		a.vars = make([]uNode, 0, numPriv+4)
		for i := range numPriv {
			vid := a.allocVar()
			a.privVarIDs[i] = vid
			if isEntry {
				// Module-scope var<private> initializers are constant expressions, so
				// every entry point starts with uniform private variables.
				a.privInNodes[i] = nodeUniform
				a.setVar(vid, nodeUniform)
			} else {
				in := a.g.newNode()
				a.privInNodes[i] = in
				a.setVar(vid, in)
			}
		}
	}
	if !isEntry {
		a.retNode = a.g.newNode()
	}
	a.pushScope()
	return a
}

func (a *uAnalyzer) allocVar() varID {
	id := a.nextVarID
	a.nextVarID++
	return id
}

func (a *uAnalyzer) getVar(vid varID) uNode {
	if int(vid) < len(a.vars) {
		if n := a.vars[vid]; n != nodeUnset {
			return n
		}
	}
	return nodeUniform
}

func (a *uAnalyzer) setVar(vid varID, n uNode) {
	idx := int(vid)
	if idx >= len(a.vars) {
		oldLen := len(a.vars)
		if idx >= cap(a.vars) {
			grown := make([]uNode, idx+1, max(idx+1, cap(a.vars)*2, 8))
			copy(grown, a.vars)
			a.vars = grown
		} else {
			a.vars = a.vars[:idx+1]
		}
		for i := oldLen; i < idx; i++ {
			a.vars[i] = nodeUnset
		}
	}
	a.vars[idx] = n
}

func (a *uAnalyzer) pushScope() {
	a.scopeMarks = append(a.scopeMarks, len(a.scopeEntries))
}

func (a *uAnalyzer) popScope() {
	n := len(a.scopeMarks) - 1
	mark := a.scopeMarks[n]
	a.scopeMarks = a.scopeMarks[:n]
	for i := mark; i < len(a.scopeEntries); i++ {
		if sym := a.scopeEntries[i].sym; sym.kind == uSymVar && int(sym.vid) < len(a.vars) {
			a.vars[sym.vid] = nodeUnset
		}
	}
	a.scopeEntries = a.scopeEntries[:mark]
}

func (a *uAnalyzer) lookupScope(name string) (uSym, bool) {
	for _, v := range slices.Backward(a.scopeEntries) {
		if v.name == name {
			return v.sym, true
		}
	}
	return uSym{}, false
}

func (a *uAnalyzer) declare(name string, sym uSym) {
	a.scopeEntries = append(a.scopeEntries, uScopeEntry{name: name, sym: sym})
}

func (a *uAnalyzer) addReq(name string, pos int, callee string, dep uNode) {
	if a.reqIdx != nil {
		key := uReqKey{pos: pos, name: name, callee: callee}
		idx, ok := a.reqIdx[key]
		if !ok {
			idx = len(a.reqs)
			a.reqIdx[key] = idx
			a.reqs = append(a.reqs, uReq{
				node:   a.g.newNode(),
				name:   name,
				pos:    pos,
				callee: callee,
			})
		}
		a.g.addEdge(a.reqs[idx].node, dep)
		return
	}
	for i := range a.reqs {
		r := &a.reqs[i]
		if r.pos == pos && r.name == name && r.callee == callee {
			a.g.addEdge(r.node, dep)
			return
		}
	}
	idx := len(a.reqs)
	a.reqs = append(a.reqs, uReq{
		node:   a.g.newNode(),
		name:   name,
		pos:    pos,
		callee: callee,
	})
	a.g.addEdge(a.reqs[idx].node, dep)
	if len(a.reqs) > 8 {
		a.reqIdx = make(map[uReqKey]int, len(a.reqs)*2)
		for i := range a.reqs {
			r := &a.reqs[i]
			a.reqIdx[uReqKey{pos: r.pos, name: r.name, callee: r.callee}] = i
		}
	}
}

func cloneVars(v []uNode) []uNode {
	if len(v) == 0 {
		return nil
	}
	return slices.Clone(v)
}

func (a *uAnalyzer) mergeVars(paths [][]uNode) []uNode {
	if len(paths) == 0 {
		return nil
	}
	if len(paths) == 1 {
		return cloneVars(paths[0])
	}
	maxLen := 0
	for _, p := range paths {
		maxLen = max(maxLen, len(p))
	}
	if maxLen == 0 {
		return nil
	}
	out := make([]uNode, maxLen)
	if len(paths) == 2 {
		p0, p1 := paths[0], paths[1]
		for i := range maxLen {
			n0, n1 := nodeUnset, nodeUnset
			if i < len(p0) {
				n0 = p0[i]
			}
			if i < len(p1) {
				n1 = p1[i]
			}
			switch {
			case n0 == nodeUnset && n1 == nodeUnset:
				out[i] = nodeUnset
			case n0 == nodeUnset:
				out[i] = n1
			case n1 == nodeUnset:
				out[i] = n0
			default:
				out[i] = a.g.join2(n0, n1)
			}
		}
		return out
	}
	var nodesBuf [8]uNode
	nodes := nodesBuf[:0]
	for i := range maxLen {
		nodes = nodes[:0]
		for _, p := range paths {
			if i < len(p) && p[i] != nodeUnset {
				nodes = append(nodes, p[i])
			}
		}
		if len(nodes) == 0 {
			out[i] = nodeUnset
		} else {
			out[i] = a.g.joinSlice(nodes)
		}
	}
	return out
}

func isBarrierBuiltin(name string) bool {
	return name == "workgroupBarrier" || name == "storageBarrier"
}

func isDerivativeOrImplicitLODBuiltin(name string) bool {
	return fragmentOnlyBuiltins[name]
}

// reachUniformityReq reports whether f or any function it transitively calls
// invokes a uniformity-requiring built-in.
func reachUniformityReq(f *fnInfo) bool {
	if f == nil {
		return false
	}
	if f.hasUniformityReq {
		return true
	}
	if len(f.calls) == 0 {
		return false
	}
	seen := make(map[*fnInfo]bool, 4)
	var walk func(*fnInfo) bool
	walk = func(cur *fnInfo) bool {
		if cur == nil || seen[cur] {
			return false
		}
		seen[cur] = true
		if cur.hasUniformityReq {
			return true
		}
		return slices.ContainsFunc(cur.calls, walk)
	}
	return walk(f)
}

// checkEntryUniformity runs WGSL §15.2 uniformity analysis on an entry point.
// uniformParams lists parameter names that are uniform (e.g. workgroup_id and
// num_workgroups in @compute); every other entry-point parameter is non-uniform.
func (c *checker) checkEntryUniformity(entry *fnInfo, stage string, uniformParams map[string]bool) {
	if entry == nil || entry.decl == nil || !reachUniformityReq(entry) {
		return
	}
	a := newUAnalyzer(c, entry, true)
	for _, prm := range entry.decl.params {
		node := nodeMayBeNonUniform
		if uniformParams[prm.name] {
			node = nodeUniform
		}
		a.declare(prm.name, uSym{kind: uSymVal, node: node})
	}
	a.stmts(entry.decl.body.stmts)
	if len(a.reqs) == 0 {
		return
	}
	rev := a.g.reverseEdges()
	nonUnif, _ := affectedBy(&rev, nodeMayBeNonUniform, nil)
	for _, req := range a.reqs {
		if nonUnif[req.node] {
			if req.callee == "" {
				fail(req.pos, "%s must only be called from uniform control flow", req.name)
			}
			if stage == "" {
				fail(req.pos, "%s must only be called from uniform control flow, and %s reaches it through %s", req.name, entry.decl.name, req.callee)
			}
			fail(req.pos, "%s must only be called from uniform control flow, and @%s %s reaches it through %s", req.name, stage, entry.decl.name, req.callee)
		}
	}
}

// checkHelperUniformity rejects uncalled user helpers that unconditionally
// violate uniformity on their own (e.g. branching on read_write storage or
// workgroup memory before a barrier).
func (c *checker) checkHelperUniformity(helpers []*fnInfo) {
	for _, f := range helpers {
		if f == nil || f.decl == nil || f.decl.pos >= c.user || !reachUniformityReq(f) {
			continue
		}
		s := c.summarizeFnUniformity(f)
		for _, req := range s.reqs {
			if req.deps.nonUniform {
				fail(req.pos, "%s must only be called from uniform control flow", req.name)
			}
		}
	}
}

// summarizeFnUniformity returns (and caches on f) the uniformity summary of a
// helper function f.
func (c *checker) summarizeFnUniformity(f *fnInfo) *fnUniformity {
	if f.uniformity != nil {
		return f.uniformity
	}
	a := newUAnalyzer(c, f, false)
	np := len(f.decl.params)
	if np > 0 {
		a.paramValNodes = make([]uNode, np)
		a.paramContentsNodes = make([]uNode, np)
		a.paramPtrVarIDs = make([]varID, np)
	}
	for i, prm := range f.decl.params {
		pv := a.g.newNode()
		a.paramValNodes[i] = pv
		a.paramPtrVarIDs[i] = noVar
		var pt ty
		if i < len(f.params) {
			pt = f.params[i]
		}
		if pt.k == kPtr {
			pc := a.g.newNode()
			vid := a.allocVar()
			a.paramContentsNodes[i] = pc
			a.paramPtrVarIDs[i] = vid
			a.setVar(vid, pc)
			a.declare(prm.name, uSym{kind: uSymPtr, node: pv, vid: vid})
		} else {
			rwTex := isStorageTexture(pt) && pt.storageAccess == shaderir.StorageAccessReadWrite
			a.declare(prm.name, uSym{kind: uSymVal, node: pv, rwStorageTex: rwTex})
		}
	}

	beh := a.stmts(f.decl.body.stmts)

	var exitPathsBuf [4][]uNode
	exitPaths := append(exitPathsBuf[:0], a.returnVars...)
	if beh&behNext != 0 {
		exitPaths = append(exitPaths, a.vars)
	}
	exitVars := a.mergeVars(exitPaths)

	rev := a.g.reverseEdges()
	numPriv := len(a.privInNodes)
	totalSources := 2 + 2*np + numPriv

	var depsOf func(u uNode) uDepSet
	if totalSources <= 64 {
		aff := make([]uint64, a.g.numNodes())
		var queueBuf [32]uNode
		queue := queueBuf[:0]
		queue = markAffectedBit(&rev, nodeMayBeNonUniform, 1<<0, aff, queue)
		queue = markAffectedBit(&rev, nodeCFStart, 1<<1, aff, queue)
		for i := range np {
			if rev.hasIncoming(a.paramValNodes[i]) {
				queue = markAffectedBit(&rev, a.paramValNodes[i], 1<<uint(2+i), aff, queue)
			}
			if a.paramPtrVarIDs[i] != noVar && rev.hasIncoming(a.paramContentsNodes[i]) {
				queue = markAffectedBit(&rev, a.paramContentsNodes[i], 1<<uint(2+np+i), aff, queue)
			}
		}
		for i, n := range a.privInNodes {
			if rev.hasIncoming(n) {
				queue = markAffectedBit(&rev, n, 1<<uint(2+2*np+i), aff, queue)
			}
		}
		depsOf = func(u uNode) uDepSet {
			if u == nodeUniform {
				return uDepSet{}
			}
			mask := aff[u]
			if mask&(1<<0) != 0 {
				return uDepSet{nonUniform: true}
			}
			d := uDepSet{cfStart: mask&(1<<1) != 0}
			for i := range np {
				if mask&(1<<uint(2+i)) != 0 {
					d.paramVal = append(d.paramVal, i)
				}
				if mask&(1<<uint(2+np+i)) != 0 {
					d.paramContents = append(d.paramContents, i)
				}
			}
			for i := range numPriv {
				if mask&(1<<uint(2+2*np+i)) != 0 {
					d.privIn = append(d.privIn, i)
				}
			}
			return d
		}
	} else {
		var queueBuf [32]uNode
		queue := queueBuf[:0]
		var nonUnif, cfStartAff []bool
		nonUnif, queue = affectedBy(&rev, nodeMayBeNonUniform, queue)
		cfStartAff, queue = affectedBy(&rev, nodeCFStart, queue)

		pValAff := make([][]bool, np)
		pContAff := make([][]bool, np)
		for i := range np {
			if rev.hasIncoming(a.paramValNodes[i]) {
				pValAff[i], queue = affectedBy(&rev, a.paramValNodes[i], queue)
			}
			if a.paramPtrVarIDs[i] != noVar && rev.hasIncoming(a.paramContentsNodes[i]) {
				pContAff[i], queue = affectedBy(&rev, a.paramContentsNodes[i], queue)
			}
		}
		var privAff [][]bool
		if numPriv > 0 {
			privAff = make([][]bool, numPriv)
			for i, n := range a.privInNodes {
				if rev.hasIncoming(n) {
					privAff[i], queue = affectedBy(&rev, n, queue)
				}
			}
		}
		depsOf = func(u uNode) uDepSet {
			if u == nodeUniform {
				return uDepSet{}
			}
			if nonUnif[u] {
				return uDepSet{nonUniform: true}
			}
			d := uDepSet{cfStart: cfStartAff[u]}
			for i := range np {
				if pValAff[i] != nil && pValAff[i][u] {
					d.paramVal = append(d.paramVal, i)
				}
				if pContAff[i] != nil && pContAff[i][u] {
					d.paramContents = append(d.paramContents, i)
				}
			}
			for i := range privAff {
				if privAff[i] != nil && privAff[i][u] {
					d.privIn = append(d.privIn, i)
				}
			}
			return d
		}
	}

	s := &fnUniformity{
		retDeps: depsOf(a.retNode),
	}
	if np > 0 {
		s.ptrOut = make([]uPtrOut, np)
	}
	if len(a.reqs) > 0 {
		s.reqs = make([]uSummaryReq, 0, len(a.reqs))
		for _, req := range a.reqs {
			callee := req.callee
			if callee == "" {
				callee = f.decl.name
			}
			s.reqs = append(s.reqs, uSummaryReq{
				name:   req.name,
				pos:    req.pos,
				callee: callee,
				deps:   depsOf(req.node),
			})
		}
	}
	for i := range np {
		vid := a.paramPtrVarIDs[i]
		if vid == noVar {
			continue
		}
		if int(vid) < len(exitVars) && exitVars[vid] != nodeUnset && exitVars[vid] != a.paramContentsNodes[i] {
			s.ptrOut[i] = uPtrOut{written: true, deps: depsOf(exitVars[vid])}
		}
	}
	for i, vid := range a.privVarIDs {
		if int(vid) < len(exitVars) && exitVars[vid] != nodeUnset && exitVars[vid] != a.privInNodes[i] {
			if s.privOut == nil {
				s.privOut = map[int]uDepSet{}
			}
			s.privOut[i] = depsOf(exitVars[vid])
		}
	}

	f.uniformity = s
	return s
}

func (a *uAnalyzer) stmts(list []stmt) behavior {
	b := behNext
	for _, s := range list {
		if b&behNext == 0 {
			break
		}
		sb := a.stmt(s)
		b = (b &^ behNext) | sb
	}
	return b
}

func (a *uAnalyzer) stmt(st stmt) behavior {
	switch s := st.(type) {
	case *block:
		a.pushScope()
		b := a.stmts(s.stmts)
		a.popScope()
		return b
	case *declStmt:
		a.decl(s)
		return behNext
	case *assignStmt:
		a.assign(s)
		return behNext
	case *incStmt:
		lv := a.evalLValue(s.lhs)
		if lv.root != noVar {
			prev := a.getVar(lv.root)
			a.setVar(lv.root, a.g.join3(prev, lv.addrNode, a.cf))
		}
		return behNext
	case *callStmt:
		a.evalCall(s.call)
		return behNext
	case *ifStmt:
		return a.ifStmt(s)
	case *switchStmt:
		return a.switchStmt(s)
	case *forStmt:
		return a.forStmt(s)
	case *whileStmt:
		return a.loop(s.cond, s.body, nil, nil, nil)
	case *loopStmt:
		return a.loop(nil, s.body, s.continuing, nil, s.breakIf)
	case *returnStmt:
		var v uNode
		if s.x != nil {
			v = a.evalExpr(s.x)
		}
		if !a.isEntry {
			if s.x != nil {
				a.g.addEdge(a.retNode, v)
			}
			a.g.addEdge(a.retNode, a.cf)
			a.returnVars = append(a.returnVars, cloneVars(a.vars))
		}
		return behReturn
	case *branchStmt:
		switch s.kind {
		case "break":
			if len(a.targets) > 0 {
				t := a.targets[len(a.targets)-1]
				t.breaks = append(t.breaks, uPathExit{cf: a.cf, vars: cloneVars(a.vars)})
			}
			return behBreak
		case "continue":
			for _, t := range slices.Backward(a.targets) {
				if !t.isSwitch {
					t.continues = append(t.continues, uPathExit{cf: a.cf, vars: cloneVars(a.vars)})
					break
				}
			}
			return behContinue
		case "discard":
			// Per WGSL §13.5.3 and §15.2, discard demotes the invocation to a helper
			// invocation that continues executing in lockstep for derivatives, so it
			// does not affect control-flow uniformity.
			return behNext
		}
	case *assertStmt:
		return behNext
	}
	return behNext
}

func (a *uAnalyzer) decl(s *declStmt) {
	switch s.kind {
	case "const":
		v := nodeUniform
		if s.init != nil {
			v = a.evalExpr(s.init)
		}
		if s.name != "_" {
			a.declare(s.name, uSym{kind: uSymVal, node: v})
		}
	case "let":
		if s.init == nil {
			return
		}
		if pi, ok := a.tryPtrExpr(s.init); ok {
			if s.name != "_" {
				a.declare(s.name, uSym{
					kind:          uSymPtr,
					node:          pi.ptrNode,
					vid:           pi.target,
					partial:       pi.partial,
					nonUniformMem: pi.nonUniformMem,
				})
			}
			return
		}
		v := a.evalExpr(s.init)
		if s.name != "_" {
			a.declare(s.name, uSym{kind: uSymVal, node: v, rwStorageTex: a.isRWStorageTexExpr(s.init)})
		}
	case "var":
		initNode := nodeUniform
		if s.init != nil {
			initNode = a.evalExpr(s.init)
		}
		vid := a.allocVar()
		a.setVar(vid, initNode)
		a.declare(s.name, uSym{kind: uSymVar, vid: vid})
	}
}

func (a *uAnalyzer) assign(s *assignStmt) {
	if s.lhs == nil {
		a.evalExpr(s.rhs)
		return
	}
	lv := a.evalLValue(s.lhs)
	rhs := a.evalExpr(s.rhs)
	if lv.root == noVar {
		return
	}
	if s.op != "=" || lv.partial {
		prev := a.getVar(lv.root)
		a.setVar(lv.root, a.g.join4(prev, rhs, lv.addrNode, a.cf))
	} else {
		a.setVar(lv.root, a.g.join3(rhs, lv.addrNode, a.cf))
	}
}

func (a *uAnalyzer) ifStmt(s *ifStmt) behavior {
	condNode := a.evalExpr(s.cond)
	cfBefore := a.cf
	varsBefore := a.vars

	cfBranch := a.g.join2(cfBefore, condNode)

	// Analyze then branch.
	a.cf = cfBranch
	a.vars = cloneVars(varsBefore)
	a.pushScope()
	behThen := a.stmts(s.then.stmts)
	a.popScope()
	cfThenEnd := a.cf
	varsThenEnd := a.vars

	// Analyze else branch (or implicit empty else).
	var behElse behavior
	var cfElseEnd uNode
	var varsElseEnd []uNode
	if s.els != nil {
		a.cf = cfBranch
		a.vars = cloneVars(varsBefore)
		behElse = a.stmt(s.els)
		cfElseEnd = a.cf
		varsElseEnd = a.vars
	} else {
		behElse = behNext
		cfElseEnd = cfBranch
		varsElseEnd = varsBefore
	}

	beh := behThen | behElse
	var fallthroughBuf [2][]uNode
	fallthroughVars := fallthroughBuf[:0]
	if behThen&behNext != 0 {
		fallthroughVars = append(fallthroughVars, varsThenEnd)
	}
	if behElse&behNext != 0 {
		fallthroughVars = append(fallthroughVars, varsElseEnd)
	}
	a.vars = a.mergeVars(fallthroughVars)

	if beh&behNext != 0 {
		if behThen == behNext && behElse == behNext {
			// Neither branch exits early, so control flow reconverges at cfBefore.
			a.cf = cfBefore
		} else {
			var cfDepsBuf [2]uNode
			cfDeps := cfDepsBuf[:0]
			if behThen&behNext != 0 {
				cfDeps = append(cfDeps, cfThenEnd)
			}
			if behElse&behNext != 0 {
				cfDeps = append(cfDeps, cfElseEnd)
			}
			a.cf = a.g.joinSlice(cfDeps)
		}
	}
	return beh
}

func (a *uAnalyzer) switchStmt(s *switchStmt) behavior {
	selNode := a.evalExpr(s.x)
	cfBefore := a.cf
	varsBefore := a.vars

	cfCaseStart := a.g.join2(cfBefore, selNode)
	target := &uLoopTarget{isSwitch: true}
	a.targets = append(a.targets, target)

	var combinedBeh behavior
	hasDefault := false
	var exitPaths [][]uNode
	var exitCFs []uNode

	for _, cs := range s.cases {
		if cs.hasDefault {
			hasDefault = true
		}
		a.cf = cfCaseStart
		a.vars = cloneVars(varsBefore)
		a.pushScope()
		b := a.stmts(cs.body.stmts)
		a.popScope()
		combinedBeh |= b
		if b&behNext != 0 {
			exitPaths = append(exitPaths, a.vars)
			exitCFs = append(exitCFs, a.cf)
		}
	}
	a.targets = a.targets[:len(a.targets)-1]

	if !hasDefault {
		combinedBeh |= behNext
		exitPaths = append(exitPaths, varsBefore)
		exitCFs = append(exitCFs, cfCaseStart)
	}
	for _, brk := range target.breaks {
		exitPaths = append(exitPaths, brk.vars)
		exitCFs = append(exitCFs, brk.cf)
	}

	// break inside a switch leaves the switch (becomes behNext).
	outBeh := combinedBeh
	if outBeh&behBreak != 0 {
		outBeh = (outBeh &^ behBreak) | behNext
	}
	a.vars = a.mergeVars(exitPaths)

	if outBeh&behNext != 0 {
		if outBeh == behNext {
			// No case returns or continues an outer loop: all invocations
			// reconverge after the switch.
			a.cf = cfBefore
		} else {
			a.cf = a.g.joinSlice(exitCFs)
		}
	}
	return outBeh
}

func (a *uAnalyzer) forStmt(s *forStmt) behavior {
	a.pushScope()
	defer a.popScope()
	if s.init != nil {
		b := a.stmt(s.init)
		if b&behNext == 0 {
			return b
		}
	}
	return a.loop(s.cond, s.body, nil, s.update, nil)
}

func (a *uAnalyzer) loop(cond expr, body *block, continuing *block, update stmt, breakIf expr) behavior {
	cfBefore := a.cf
	varsBefore := a.vars

	// Create loop-header nodes for CF and every live mutable variable so the
	// back-edge can connect them after analyzing body and continuing.
	cfLoopStart := a.g.newNode()
	a.g.addEdge(cfLoopStart, cfBefore)

	var loopStartVars []uNode
	if len(varsBefore) > 0 {
		loopStartVars = make([]uNode, len(varsBefore))
		for vid, prev := range varsBefore {
			if prev == nodeUnset {
				loopStartVars[vid] = nodeUnset
				continue
			}
			phi := a.g.newNode()
			a.g.addEdge(phi, prev)
			loopStartVars[vid] = phi
		}
	}

	target := &uLoopTarget{isSwitch: false}
	a.targets = append(a.targets, target)

	a.cf = cfLoopStart
	a.vars = cloneVars(loopStartVars)

	if cond != nil {
		condNode := a.evalExpr(cond)
		cfCond := a.g.join2(a.cf, condNode)
		// When cond is false, the loop exits via break.
		target.breaks = append(target.breaks, uPathExit{cf: cfCond, vars: cloneVars(a.vars)})
		a.cf = cfCond
	}
	cfBodyStart := a.cf

	// The loop body's scope stays open for the continuing block and break if.
	a.pushScope()
	behBody := a.stmts(body.stmts)
	cfBodyEnd := a.cf
	varsBodyEnd := a.vars

	reachesCont := behBody&(behNext|behContinue) != 0

	var cfBack uNode
	var varsBack []uNode
	backReachable := false
	var contBeh behavior

	if reachesCont {
		var contVarBuf [4][]uNode
		var contCFBuf [4]uNode
		contVarPaths := contVarBuf[:0]
		contCFs := contCFBuf[:0]
		if behBody&behNext != 0 {
			contVarPaths = append(contVarPaths, varsBodyEnd)
			contCFs = append(contCFs, cfBodyEnd)
		}
		for _, cont := range target.continues {
			contVarPaths = append(contVarPaths, cont.vars)
			contCFs = append(contCFs, cont.cf)
		}
		varsContStart := a.mergeVars(contVarPaths)
		var cfContStart uNode
		if behBody&^(behNext|behContinue) == 0 {
			// Body never breaks or returns: all invocations entering body reach continuing.
			cfContStart = cfBodyStart
		} else {
			cfContStart = a.g.joinSlice(contCFs)
		}

		a.cf = cfContStart
		a.vars = varsContStart
		if continuing != nil {
			contBeh = a.stmts(continuing.stmts)
		} else if update != nil {
			contBeh = a.stmt(update)
		} else {
			contBeh = behNext
		}
		if contBeh&behNext != 0 {
			if breakIf != nil {
				biNode := a.evalExpr(breakIf)
				cfBI := a.g.join2(a.cf, biNode)
				target.breaks = append(target.breaks, uPathExit{cf: cfBI, vars: cloneVars(a.vars)})
				cfBack = cfBI
			} else {
				cfBack = a.cf
			}
			varsBack = a.vars
			backReachable = true
		}
	}
	a.popScope()
	a.targets = a.targets[:len(a.targets)-1]

	if backReachable {
		a.g.addEdge(cfLoopStart, cfBack)
		for vid, phi := range loopStartVars {
			if phi == nodeUnset {
				continue
			}
			if vid < len(varsBack) && varsBack[vid] != nodeUnset && varsBack[vid] != phi {
				a.g.addEdge(phi, varsBack[vid])
			}
		}
	}

	// Compute loop exit behavior and post-loop state.
	hasReturn := (behBody|contBeh)&behReturn != 0
	hasBreak := len(target.breaks) > 0
	var outBeh behavior
	if hasReturn {
		outBeh |= behReturn
	}
	if hasBreak {
		outBeh |= behNext
		var breakVarBuf [4][]uNode
		var breakCFBuf [4]uNode
		breakVarPaths := breakVarBuf[:0]
		breakCFs := breakCFBuf[:0]
		for _, brk := range target.breaks {
			breakVarPaths = append(breakVarPaths, brk.vars)
			breakCFs = append(breakCFs, brk.cf)
		}
		a.vars = a.mergeVars(breakVarPaths)
		if !hasReturn {
			// No return inside the loop: every invocation that entered the loop
			// exits via break and reconverges at cfBefore.
			a.cf = cfBefore
		} else {
			a.cf = a.g.joinSlice(breakCFs)
		}
	}
	return outBeh
}

type uLVal struct {
	root          varID
	partial       bool
	addrNode      uNode
	nonUniformMem bool
}

type uPtrInfo struct {
	target        varID
	partial       bool
	ptrNode       uNode
	nonUniformMem bool
}

// evalLValue resolves an assignment/address-of target, evaluating any index
// expressions left-to-right.
func (a *uAnalyzer) evalLValue(e expr) uLVal {
	switch x := e.(type) {
	case *identExpr:
		if sym, ok := a.lookupScope(x.name); ok {
			switch sym.kind {
			case uSymVar:
				return uLVal{root: sym.vid, addrNode: nodeUniform}
			case uSymPtr:
				return uLVal{root: sym.vid, partial: sym.partial, addrNode: sym.node, nonUniformMem: sym.nonUniformMem}
			}
		}
		if g := a.c.global.names[x.name]; g != nil {
			switch g.kind {
			case symPrivate:
				return uLVal{root: a.privVarIDs[g.local], addrNode: nodeUniform}
			case symWorkgroup:
				return uLVal{root: noVar, addrNode: nodeUniform, nonUniformMem: true}
			case symBinding:
				return uLVal{root: noVar, addrNode: nodeUniform, nonUniformMem: a.isNonUniformBinding(g)}
			}
		}
		return uLVal{root: noVar, addrNode: nodeUniform}
	case *memberExpr:
		base := a.evalLValue(x.x)
		base.partial = true
		return base
	case *indexExpr:
		base := a.evalLValue(x.x)
		idx := a.evalExpr(x.i)
		base.partial = true
		base.addrNode = a.g.join2(base.addrNode, idx)
		return base
	case *unaryExpr:
		if x.op == "*" {
			pi, _ := a.tryPtrExpr(x.x)
			return uLVal{root: pi.target, partial: pi.partial, addrNode: pi.ptrNode, nonUniformMem: pi.nonUniformMem}
		}
	}
	return uLVal{root: noVar, addrNode: nodeUniform}
}

// tryPtrExpr evaluates e if e denotes a pointer value (&x or a pointer symbol).
func (a *uAnalyzer) tryPtrExpr(e expr) (uPtrInfo, bool) {
	switch x := e.(type) {
	case *unaryExpr:
		if x.op == "&" {
			lv := a.evalLValue(x.x)
			return uPtrInfo{
				target:        lv.root,
				partial:       lv.partial,
				ptrNode:       lv.addrNode,
				nonUniformMem: lv.nonUniformMem,
			}, true
		}
	case *identExpr:
		if sym, ok := a.lookupScope(x.name); ok && sym.kind == uSymPtr {
			return uPtrInfo{
				target:        sym.vid,
				partial:       sym.partial,
				ptrNode:       sym.node,
				nonUniformMem: sym.nonUniformMem,
			}, true
		}
	}
	return uPtrInfo{}, false
}

func (a *uAnalyzer) readPtr(pi uPtrInfo) uNode {
	var contents uNode
	if pi.target != noVar {
		contents = a.getVar(pi.target)
	} else if pi.nonUniformMem {
		contents = nodeMayBeNonUniform
	} else {
		contents = nodeUniform
	}
	return a.g.join2(pi.ptrNode, contents)
}

func (a *uAnalyzer) isNonUniformBinding(sym *symbol) bool {
	if sym == nil || sym.kind != symBinding {
		return false
	}
	b := a.c.prog.Bindings[sym.binding]
	return b.Kind == shaderir.BindingStorageBufferReadWrite
}

func (a *uAnalyzer) isRWStorageTexExpr(e expr) bool {
	id, ok := e.(*identExpr)
	if !ok {
		return false
	}
	if sym, ok := a.lookupScope(id.name); ok {
		return sym.rwStorageTex
	}
	if g := a.c.global.names[id.name]; g != nil && g.kind == symBinding {
		return isStorageTexture(g.t) && g.t.storageAccess == shaderir.StorageAccessReadWrite
	}
	return false
}

func (a *uAnalyzer) evalExpr(e expr) uNode {
	if e == nil {
		return nodeUniform
	}
	switch x := e.(type) {
	case *litExpr:
		return nodeUniform
	case *identExpr:
		return a.evalIdent(x)
	case *unaryExpr:
		switch x.op {
		case "*":
			if pi, ok := a.tryPtrExpr(x.x); ok {
				return a.readPtr(pi)
			}
			return a.evalExpr(x.x)
		case "&":
			lv := a.evalLValue(x.x)
			return lv.addrNode
		default:
			return a.evalExpr(x.x)
		}
	case *binaryExpr:
		lhs := a.evalExpr(x.x)
		if x.op == "&&" || x.op == "||" {
			// Short-circuit: RHS runs only when LHS does not short-circuit.
			cfBefore := a.cf
			varsBefore := a.vars
			a.cf = a.g.join2(cfBefore, lhs)
			a.vars = cloneVars(varsBefore)
			rhs := a.evalExpr(x.y)
			varsAfterRHS := a.vars
			// Merge state from short-circuited and evaluated paths.
			paths := [2][]uNode{varsBefore, varsAfterRHS}
			a.vars = a.mergeVars(paths[:])
			a.cf = cfBefore
			return a.g.join2(lhs, rhs)
		}
		rhs := a.evalExpr(x.y)
		return a.g.join2(lhs, rhs)
	case *memberExpr:
		if id, ok := x.x.(*identExpr); ok {
			if g := a.c.global.names[id.name]; g != nil && g.kind == symBuiltin {
				// nsh.* and uniforms.* are always uniform.
				return nodeUniform
			}
		}
		if pi, ok := a.tryPtrExpr(x.x); ok {
			return a.readPtr(pi)
		}
		return a.evalExpr(x.x)
	case *indexExpr:
		var base uNode
		if pi, ok := a.tryPtrExpr(x.x); ok {
			base = a.readPtr(pi)
		} else {
			base = a.evalExpr(x.x)
		}
		idx := a.evalExpr(x.i)
		return a.g.join2(base, idx)
	case *callExpr:
		return a.evalCall(x)
	}
	return nodeUniform
}

func (a *uAnalyzer) evalIdent(x *identExpr) uNode {
	if sym, ok := a.lookupScope(x.name); ok {
		switch sym.kind {
		case uSymVal:
			return sym.node
		case uSymVar:
			return a.getVar(sym.vid)
		case uSymPtr:
			return sym.node
		}
	}
	if g := a.c.global.names[x.name]; g != nil {
		switch g.kind {
		case symConst, symBuiltin:
			return nodeUniform
		case symPrivate:
			return a.getVar(a.privVarIDs[g.local])
		case symWorkgroup:
			return nodeMayBeNonUniform
		case symBinding:
			if a.isNonUniformBinding(g) {
				return nodeMayBeNonUniform
			}
			return nodeUniform
		}
	}
	return nodeUniform
}

func (a *uAnalyzer) evalCall(x *callExpr) uNode {
	name := x.fn.name
	if sym := a.c.lookupGlobal(name); sym != nil && sym.kind == symFn {
		return a.evalUserCall(sym.fn, x)
	}
	if isBarrierBuiltin(name) {
		a.addReq(name, x.at(), "", a.cf)
		return nodeUniform
	}
	if isDerivativeOrImplicitLODBuiltin(name) {
		for _, arg := range x.args {
			a.evalExpr(arg)
		}
		a.addReq(name, x.at(), "", a.cf)
		// WGSL §15.2.7: derivatives and implicit-LOD texture samples yield non-uniform values.
		return nodeMayBeNonUniform
	}
	if name == "arrayLength" {
		// Buffer length is uniform across all invocations, even for read_write storage buffers.
		return nodeUniform
	}
	if name == "textureLoad" {
		var argBuf [8]uNode
		argNodes := argBuf[:0]
		for _, arg := range x.args {
			argNodes = append(argNodes, a.evalExpr(arg))
		}
		if len(x.args) > 0 && a.isRWStorageTexExpr(x.args[0]) {
			return nodeMayBeNonUniform
		}
		return a.g.joinSlice(argNodes)
	}
	if strings.HasPrefix(name, "atomic") || strings.HasPrefix(name, "rayQuery") {
		for _, arg := range x.args {
			a.evalExpr(arg)
		}
		return nodeMayBeNonUniform
	}
	switch len(x.args) {
	case 0:
		return nodeUniform
	case 1:
		return a.evalExpr(x.args[0])
	case 2:
		return a.g.join2(a.evalExpr(x.args[0]), a.evalExpr(x.args[1]))
	case 3:
		return a.g.join3(a.evalExpr(x.args[0]), a.evalExpr(x.args[1]), a.evalExpr(x.args[2]))
	}
	var argBuf [8]uNode
	argNodes := argBuf[:0]
	for _, arg := range x.args {
		argNodes = append(argNodes, a.evalExpr(arg))
	}
	return a.g.joinSlice(argNodes)
}

func (a *uAnalyzer) evalUserCall(callee *fnInfo, x *callExpr) uNode {
	s := a.c.summarizeFnUniformity(callee)

	nargs := len(x.args)
	var argValsBuf [8]uNode
	var argContentsBuf [8]uNode
	var argPtrsBuf [8]uPtrInfo
	var isPtrArgBuf [8]bool
	var argVals, argContents []uNode
	var argPtrs []uPtrInfo
	var isPtrArg []bool
	if nargs <= len(argValsBuf) {
		argVals = argValsBuf[:nargs]
		argContents = argContentsBuf[:nargs]
		argPtrs = argPtrsBuf[:nargs]
		isPtrArg = isPtrArgBuf[:nargs]
	} else {
		argVals = make([]uNode, nargs)
		argContents = make([]uNode, nargs)
		argPtrs = make([]uPtrInfo, nargs)
		isPtrArg = make([]bool, nargs)
	}

	for i, arg := range x.args {
		if i < len(callee.params) && callee.params[i].k == kPtr {
			pi, _ := a.tryPtrExpr(arg)
			isPtrArg[i] = true
			argPtrs[i] = pi
			argVals[i] = pi.ptrNode
			if pi.target != noVar {
				argContents[i] = a.getVar(pi.target)
			} else if pi.nonUniformMem {
				argContents[i] = nodeMayBeNonUniform
			} else {
				argContents[i] = nodeUniform
			}
		} else {
			argVals[i] = a.evalExpr(arg)
		}
	}

	// Snapshot pre-call private variable nodes so multiple outputs from the same
	// call see the call's entry state.
	var prePrivBuf [8]uNode
	var prePriv []uNode
	if len(a.privVarIDs) > 0 {
		if len(a.privVarIDs) <= len(prePrivBuf) {
			prePriv = prePrivBuf[:len(a.privVarIDs)]
		} else {
			prePriv = make([]uNode, len(a.privVarIDs))
		}
		for i, vid := range a.privVarIDs {
			prePriv[i] = a.getVar(vid)
		}
	}
	preCF := a.cf

	resolveDeps := func(d uDepSet) uNode {
		if d.nonUniform {
			return nodeMayBeNonUniform
		}
		var nodesBuf [8]uNode
		nodes := nodesBuf[:0]
		if d.cfStart {
			nodes = append(nodes, preCF)
		}
		for _, idx := range d.paramVal {
			if idx < len(argVals) {
				nodes = append(nodes, argVals[idx])
			}
		}
		for _, idx := range d.paramContents {
			if idx < len(argContents) {
				nodes = append(nodes, argContents[idx])
			}
		}
		for _, pIdx := range d.privIn {
			if pIdx < len(prePriv) {
				nodes = append(nodes, prePriv[pIdx])
			}
		}
		return a.g.joinSlice(nodes)
	}

	for _, req := range s.reqs {
		a.addReq(req.name, req.pos, req.callee, resolveDeps(req.deps))
	}

	retNode := resolveDeps(s.retDeps)

	// Update pointer arguments modified by callee.
	for i, po := range s.ptrOut {
		if !po.written || i >= len(argPtrs) || !isPtrArg[i] {
			continue
		}
		pi := argPtrs[i]
		if pi.target == noVar {
			continue
		}
		outVal := resolveDeps(po.deps)
		if pi.partial {
			a.setVar(pi.target, a.g.join4(a.getVar(pi.target), outVal, pi.ptrNode, preCF))
		} else {
			a.setVar(pi.target, a.g.join3(outVal, pi.ptrNode, preCF))
		}
	}

	// Update module-scope var<private> variables modified by callee.
	for pIdx, d := range s.privOut {
		if pIdx < len(a.privVarIDs) {
			a.setVar(a.privVarIDs[pIdx], a.g.join2(resolveDeps(d), preCF))
		}
	}

	return retNode
}
