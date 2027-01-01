package flow

import (
	"cmp"
	"math"
	"slices"
)

// The layout is a layered (Sugiyama) drawing in four steps: cycles are
// broken by reversing back edges, nodes are ranked so edges point down the
// ranks and stay short, ranks are ordered to reduce crossings, and nodes
// are placed across their rank as close to their neighbours as the gaps
// allow. Edges spanning several ranks pass through dummy nodes, which keep
// their path clear and become the bends of orthogonal routes.
//
// The algorithm works along two axes: breadth runs across a rank and depth
// down the ranks. Top to bottom maps them to x and y, left to right to y
// and x.

// portInset keeps an edge's end this far inside a node's side, clear of
// its rounded corners.
const portInset = 24

type point struct{ x, y float64 }

type layoutNode struct{ width, height float64 }

// layoutEdge joins two nodes; dashed edges keep off solid ones' tracks.
type layoutEdge struct {
	source, target int
	dashed         bool
}

type spacing struct {
	// node separates nodes across a rank, rank separates the ranks and edge
	// separates edges passing between nodes.
	node, rank, edge float64
}

type layoutResult struct {
	// x and y are each node's top left corner.
	x, y          []float64
	width, height float64
	// routes are each edge's points from its source to its target, nil for
	// edges the layout ignores.
	routes [][]point
	// Rank spatial index for O(log R + N/R) hit testing: ranks are strictly
	// disjoint along the depth axis (y for TopToBottom, x for LeftToRight).
	direction  Direction
	rankTop    []float64
	rankBottom []float64
	rankOff    []int
	rankNodes  []int
}

// vertex is a node of the layered graph: a real node or a dummy that an
// edge spanning several ranks passes through.
type vertex struct {
	breadth, depth float64
	rank           int
	dummy          bool
	pos            float64
	index          int
	up, down       []int
}

func layout(nodes []layoutNode, edges []layoutEdge, direction Direction, gaps spacing) layoutResult {
	n := len(nodes)
	result := layoutResult{x: make([]float64, n), y: make([]float64, n), routes: make([][]point, len(edges)), direction: direction}
	if n == 0 {
		return result
	}
	across := func(nd layoutNode) (float64, float64) {
		if direction == LeftToRight {
			return nd.height, nd.width
		}
		return nd.width, nd.height
	}

	valid := make([]bool, len(edges))
	for i, e := range edges {
		valid[i] = e.source >= 0 && e.source < n && e.target >= 0 && e.target < n && e.source != e.target
	}
	reversed := breakCycles(n, edges, valid)
	from := func(i int) (int, int) {
		if reversed[i] {
			return edges[i].target, edges[i].source
		}
		return edges[i].source, edges[i].target
	}
	ranks := rank(n, edges, valid, from)

	// Precompute total dummy vertices and total chain length so vertices,
	// chains, and adjacency slices each allocate from a single flat slab.
	totalDummies := 0
	totalChainLen := 0
	for i := range edges {
		if !valid[i] {
			continue
		}
		u, v := from(i)
		span := ranks[v] - ranks[u]
		if span > 1 {
			totalDummies += span - 1
		}
		totalChainLen += max(span, 1) + 1
	}

	totalVerts := n + totalDummies
	vertices := make([]vertex, n, totalVerts)
	for i, nd := range nodes {
		b, d := across(nd)
		vertices[i] = vertex{breadth: b, depth: d, rank: ranks[i]}
	}
	downCount := make([]int, totalVerts)
	upCount := make([]int, totalVerts)
	chainSlab := make([]int, 0, totalChainLen)
	chains := make([][]int, len(edges))
	for i := range edges {
		if !valid[i] {
			continue
		}
		u, v := from(i)
		start := len(chainSlab)
		chainSlab = append(chainSlab, u)
		for r := ranks[u] + 1; r < ranks[v]; r++ {
			vertices = append(vertices, vertex{breadth: 0, rank: r, dummy: true})
			chainSlab = append(chainSlab, len(vertices)-1)
		}
		chainSlab = append(chainSlab, v)
		chain := chainSlab[start:len(chainSlab):len(chainSlab)]
		for j := 1; j < len(chain); j++ {
			downCount[chain[j-1]]++
			upCount[chain[j]]++
		}
		chains[i] = chain
	}
	totalLinks := 0
	for _, c := range downCount {
		totalLinks += c
	}
	downSlab := make([]int, totalLinks)
	upSlab := make([]int, totalLinks)
	dOff, uOff := 0, 0
	for i := range vertices {
		dc, uc := downCount[i], upCount[i]
		vertices[i].down = downSlab[dOff : dOff : dOff+dc]
		dOff += dc
		vertices[i].up = upSlab[uOff : uOff : uOff+uc]
		uOff += uc
	}
	for _, chain := range chains {
		for j := 1; j < len(chain); j++ {
			a, b := chain[j-1], chain[j]
			vertices[a].down = append(vertices[a].down, b)
			vertices[b].up = append(vertices[b].up, a)
		}
	}

	layers := order(vertices)
	place(vertices, layers, gaps)

	// Ranks take the depth of their deepest node; nodes center in them.
	numRanks := len(layers)
	top := make([]float64, numRanks)
	depth := make([]float64, numRanks)
	rankRealCount := make([]int, numRanks)
	for r, layer := range layers {
		for _, v := range layer {
			depth[r] = max(depth[r], vertices[v].depth)
			if v < n {
				rankRealCount[r]++
			}
		}
		if r > 0 {
			top[r] = top[r-1] + depth[r-1] + gaps.rank
		}
	}
	rankBottom := make([]float64, numRanks)
	rankOff := make([]int, numRanks+1)
	for r := range numRanks {
		rankBottom[r] = top[r] + depth[r]
		rankOff[r+1] = rankOff[r] + rankRealCount[r]
	}
	rankNodes := make([]int, n)
	rankCursor := make([]int, numRanks)
	copy(rankCursor, rankOff[:numRanks])
	for i := range n {
		r := vertices[i].rank
		rankNodes[rankCursor[r]] = i
		rankCursor[r]++
	}
	result.rankTop = top
	result.rankBottom = rankBottom
	result.rankOff = rankOff
	result.rankNodes = rankNodes

	start := func(v int) float64 { return top[vertices[v].rank] + (depth[vertices[v].rank]-vertices[v].depth)/2 }
	minBreadth := math.Inf(1)
	for _, v := range vertices {
		minBreadth = min(minBreadth, v.pos-v.breadth/2)
	}
	for i := range vertices {
		vertices[i].pos -= minBreadth
	}
	world := func(b, d float64) point {
		if direction == LeftToRight {
			return point{d, b}
		}
		return point{b, d}
	}
	for i := range n {
		v := vertices[i]
		corner := world(v.pos-v.breadth/2, start(i))
		result.x[i], result.y[i] = corner.x, corner.y
		size := world(v.breadth, v.depth)
		result.width, result.height = max(result.width, corner.x+size.x), max(result.height, corner.y+size.y)
	}

	lines := straighten(vertices, layers, chains, totalChainLen, gaps)
	tracks := assignTracks(vertices, numRanks, chains, lines, edges, n, totalChainLen)
	routeSlab := make([]point, 0, totalChainLen*2)
	for i, chain := range chains {
		if chain == nil {
			continue
		}
		xs := lines[i]
		edgeTracks := tracks[i]
		first, last := chain[0], chain[len(chain)-1]
		need := 2*len(chain) + 2
		if cap(routeSlab)-len(routeSlab) < need {
			routeSlab = make([]point, 0, max(need, 256))
		}
		ptStart := len(routeSlab)
		routeSlab = append(routeSlab, point{xs[0], start(first) + vertices[first].depth})
		for j := 1; j < len(chain); j++ {
			if math.Abs(xs[j-1]-xs[j]) < .5 {
				continue
			}
			r := vertices[chain[j-1]].rank
			bottom := top[r] + depth[r]
			k := edgeTracks[j]
			d := bottom + gaps.rank*float64(k.index+1)/float64(k.count+1)
			routeSlab = append(routeSlab, point{xs[j-1], d}, point{xs[j], d})
		}
		// Runs straighter than half a DIP stay straight, so the edge ends
		// in line with its last bend.
		routeSlab = append(routeSlab, point{routeSlab[len(routeSlab)-1].x, start(last)})
		points := simplify(routeSlab[ptStart:])
		routeSlab = routeSlab[:ptStart+len(points)]
		for j := range points {
			points[j] = world(points[j].x, points[j].y)
		}
		if reversed[i] {
			slices.Reverse(points)
		}
		result.routes[i] = points[:len(points):len(points)]
	}
	return result
}

// breakCycles reverses the edges a depth-first search finds pointing back
// to a node still on its path, which leaves the graph acyclic.
func breakCycles(n int, edges []layoutEdge, valid []bool) []bool {
	outOff := make([]int, n+1)
	validCount := 0
	for i, e := range edges {
		if valid[i] {
			outOff[e.source+1]++
			validCount++
		}
	}
	for i := range n {
		outOff[i+1] += outOff[i]
	}
	outEdges := make([]int, validCount)
	cursor := make([]int, n)
	copy(cursor, outOff[:n])
	for i, e := range edges {
		if valid[i] {
			outEdges[cursor[e.source]] = i
			cursor[e.source]++
		}
	}
	reversed := make([]bool, len(edges))
	state := make([]uint8, n)
	type frame struct{ node, next, end int }
	stack := make([]frame, 0, min(n, 64))
	for root := range n {
		if state[root] != 0 {
			continue
		}
		stack = append(stack[:0], frame{root, outOff[root], outOff[root+1]})
		state[root] = 1
		for len(stack) > 0 {
			f := &stack[len(stack)-1]
			if f.next == f.end {
				state[f.node] = 2
				stack = stack[:len(stack)-1]
				continue
			}
			e := outEdges[f.next]
			f.next++
			switch t := edges[e].target; state[t] {
			case 1:
				reversed[e] = true
			case 0:
				state[t] = 1
				stack = append(stack, frame{t, outOff[t], outOff[t+1]})
			}
		}
	}
	return reversed
}

// rank places each node below its predecessors by longest path, then moves
// nodes within the room their neighbours leave toward the median of the
// ranks that would make their edges shortest, which brings sources down
// beside their successors.
func rank(n int, edges []layoutEdge, valid []bool, from func(int) (int, int)) []int {
	predOff := make([]int, n+1)
	succOff := make([]int, n+1)
	indegree := make([]int, n)
	validCount := 0
	for i := range edges {
		if !valid[i] {
			continue
		}
		u, v := from(i)
		succOff[u+1]++
		predOff[v+1]++
		indegree[v]++
		validCount++
	}
	for i := range n {
		succOff[i+1] += succOff[i]
		predOff[i+1] += predOff[i]
	}
	succNodes := make([]int, validCount)
	predNodes := make([]int, validCount)
	sCur := make([]int, n)
	pCur := make([]int, n)
	copy(sCur, succOff[:n])
	copy(pCur, predOff[:n])
	for i := range edges {
		if !valid[i] {
			continue
		}
		u, v := from(i)
		succNodes[sCur[u]] = v
		sCur[u]++
		predNodes[pCur[v]] = u
		pCur[v]++
	}
	topo := make([]int, 0, n)
	for v := range n {
		if indegree[v] == 0 {
			topo = append(topo, v)
		}
	}
	for head := 0; head < len(topo); head++ {
		u := topo[head]
		for _, w := range succNodes[succOff[u]:succOff[u+1]] {
			if indegree[w]--; indegree[w] == 0 {
				topo = append(topo, w)
			}
		}
	}
	ranks := make([]int, n)
	for _, v := range topo {
		for _, u := range predNodes[predOff[v]:predOff[v+1]] {
			ranks[v] = max(ranks[v], ranks[u]+1)
		}
	}
	wants := make([]int, 0, 32)
	for pass := range 4 {
		changed := false
		for k := range topo {
			v := topo[k]
			if pass%2 == 0 {
				v = topo[len(topo)-1-k]
			}
			ps := predNodes[predOff[v]:predOff[v+1]]
			ss := succNodes[succOff[v]:succOff[v+1]]
			if len(ps)+len(ss) == 0 {
				continue
			}
			lo, hi := math.MinInt, math.MaxInt
			wants = wants[:0]
			for _, u := range ps {
				lo = max(lo, ranks[u]+1)
				wants = append(wants, ranks[u]+1)
			}
			for _, w := range ss {
				hi = min(hi, ranks[w]-1)
				wants = append(wants, ranks[w]-1)
			}
			slices.Sort(wants)
			low, high := wants[(len(wants)-1)/2], wants[len(wants)/2]
			want := min(max(ranks[v], low), high)
			want = min(max(want, lo), hi)
			if want != ranks[v] {
				ranks[v], changed = want, true
			}
		}
		if !changed {
			break
		}
	}
	lowest := math.MaxInt
	for _, r := range ranks {
		lowest = min(lowest, r)
	}
	for i := range ranks {
		ranks[i] -= lowest
	}
	return ranks
}

type baryItem struct {
	center float64
	order  int
	v      int
}

// order arranges each rank by the barycenters of its neighbours, sweeping
// down and up, and keeps the arrangement with the fewest crossings.
func order(vertices []vertex) [][]int {
	ranks := 0
	for _, v := range vertices {
		ranks = max(ranks, v.rank+1)
	}
	counts := make([]int, ranks)
	for _, v := range vertices {
		counts[v.rank]++
	}
	layerSlab := make([]int, len(vertices))
	layers := make([][]int, ranks)
	maxLayer := 0
	maxLower := 0
	off := 0
	for r, c := range counts {
		layers[r] = layerSlab[off : off : off+c]
		off += c
		if c > maxLayer {
			maxLayer = c
		}
		if r > 0 && c > maxLower {
			maxLower = c
		}
	}
	for i, v := range vertices {
		layers[v.rank] = append(layers[v.rank], i)
	}
	vIndex := make([]int, len(vertices))
	for _, layer := range layers {
		for k, v := range layer {
			vIndex[v] = k
		}
	}
	bestSlab := make([]int, len(vertices))
	copy(bestSlab, layerSlab)
	best := make([][]int, ranks)
	off = 0
	for r, c := range counts {
		best[r] = bestSlab[off : off+c : off+c]
		off += c
	}
	tree := make([]int, maxLower+1)
	bestCrossings := crossingsWithIndex(vertices, layers, tree, vIndex)
	baryBuf := make([]baryItem, 0, maxLayer)
	sweep := func(r int, useUp bool) {
		layer := layers[r]
		if len(layer) <= 1 {
			return
		}
		bary := baryBuf[:0]
		sorted := true
		prevCenter := math.Inf(-1)
		for k, v := range layer {
			var adjacent []int
			if useUp {
				adjacent = vertices[v].up
			} else {
				adjacent = vertices[v].down
			}
			var c float64
			if len(adjacent) == 0 {
				c = float64(k)
			} else {
				sum := 0
				for _, u := range adjacent {
					sum += vIndex[u]
				}
				c = float64(sum) / float64(len(adjacent))
			}
			if c < prevCenter {
				sorted = false
			}
			prevCenter = c
			bary = append(bary, baryItem{center: c, order: k, v: v})
		}
		if sorted {
			return
		}
		slices.SortFunc(bary, func(a, b baryItem) int {
			if a.center < b.center {
				return -1
			}
			if a.center > b.center {
				return 1
			}
			return a.order - b.order
		})
		for k, item := range bary {
			layer[k] = item.v
			vIndex[item.v] = k
		}
	}
	for iteration := range 12 {
		if iteration%2 == 0 {
			for r := 1; r < ranks; r++ {
				sweep(r, true)
			}
		} else {
			for r := ranks - 2; r >= 0; r-- {
				sweep(r, false)
			}
		}
		if c := crossingsWithIndex(vertices, layers, tree, vIndex); c < bestCrossings {
			copy(bestSlab, layerSlab)
			bestCrossings = c
			if c == 0 {
				break
			}
		}
	}
	for _, layer := range best {
		for k, v := range layer {
			vertices[v].index = k
		}
	}
	return best
}

// crossings counts the pairs of edges that cross between adjacent ranks
// using a Fenwick tree (Barth–Jünger–Mutzel) in O(E log V) time.
func crossings(vertices []vertex, layers [][]int) int {
	maxLower := 0
	for r := 1; r < len(layers); r++ {
		if len(layers[r]) > maxLower {
			maxLower = len(layers[r])
		}
	}
	var tree []int
	if maxLower > 1 {
		tree = make([]int, maxLower+1)
	}
	return crossingsWithTree(vertices, layers, tree)
}

func crossingsWithIndex(vertices []vertex, layers [][]int, tree, vIndex []int) int {
	total := 0
	for r := 0; r+1 < len(layers); r++ {
		upper, lower := layers[r], layers[r+1]
		uLen, m := len(upper), len(lower)
		if uLen <= 1 || m <= 1 {
			continue
		}
		if cap(tree) < m+1 {
			tree = make([]int, m+1)
		} else {
			tree = tree[:m+1]
			clear(tree)
		}
		inserted := 0
		lastU := uLen - 1
		for ui, u := range upper {
			down := vertices[u].down
			dLen := len(down)
			if dLen == 0 {
				continue
			}
			if dLen == 1 {
				b := vIndex[down[0]]
				if inserted > 0 && b < m-1 {
					sum := 0
					for idx := b + 1; idx > 0; idx &= idx - 1 {
						sum += tree[idx]
					}
					total += inserted - sum
				}
				if ui < lastU {
					for idx := b + 1; idx <= m; idx += idx & -idx {
						tree[idx]++
					}
					inserted++
				}
				continue
			}
			if inserted > 0 {
				for _, v := range down {
					b := vIndex[v]
					if b == m-1 {
						continue
					}
					sum := 0
					for idx := b + 1; idx > 0; idx &= idx - 1 {
						sum += tree[idx]
					}
					total += inserted - sum
				}
			}
			if ui < lastU {
				for _, v := range down {
					for idx := vIndex[v] + 1; idx <= m; idx += idx & -idx {
						tree[idx]++
					}
					inserted++
				}
			}
		}
	}
	return total
}

func crossingsWithTree(vertices []vertex, layers [][]int, tree []int) int {
	total := 0
	for r := 0; r+1 < len(layers); r++ {
		upper, lower := layers[r], layers[r+1]
		uLen, m := len(upper), len(lower)
		if uLen <= 1 || m <= 1 {
			continue
		}
		if cap(tree) < m+1 {
			tree = make([]int, m+1)
		} else {
			tree = tree[:m+1]
			clear(tree)
		}
		inserted := 0
		lastU := uLen - 1
		for ui, u := range upper {
			down := vertices[u].down
			dLen := len(down)
			if dLen == 0 {
				continue
			}
			if dLen == 1 {
				b := vertices[down[0]].index
				if inserted > 0 && b < m-1 {
					sum := 0
					for idx := b + 1; idx > 0; idx &= idx - 1 {
						sum += tree[idx]
					}
					total += inserted - sum
				}
				if ui < lastU {
					for idx := b + 1; idx <= m; idx += idx & -idx {
						tree[idx]++
					}
					inserted++
				}
				continue
			}
			if inserted > 0 {
				for _, v := range down {
					b := vertices[v].index
					if b == m-1 {
						continue
					}
					sum := 0
					for idx := b + 1; idx > 0; idx &= idx - 1 {
						sum += tree[idx]
					}
					total += inserted - sum
				}
			}
			if ui < lastU {
				for _, v := range down {
					for idx := vertices[v].index + 1; idx <= m; idx += idx & -idx {
						tree[idx]++
					}
					inserted++
				}
			}
		}
	}
	return total
}

type isoBlock struct {
	value, weight float64
	count         int
}

// place sets each vertex's breadth position: alternate sweeps move each rank
// toward the mean position of its neighbours above or below, as close as
// its order and gaps allow. Dummies weigh more, which keeps long edges
// straight.
func place(vertices []vertex, layers [][]int, gaps spacing) {
	separation := func(a, b *vertex) float64 {
		gap := gaps.node
		switch {
		case a.dummy && b.dummy:
			gap = gaps.edge
		case a.dummy || b.dummy:
			gap = max(gaps.edge, gaps.node/2)
		}
		return (a.breadth+b.breadth)/2 + gap
	}
	maxLayer := 0
	for _, layer := range layers {
		maxLayer = max(maxLayer, len(layer))
		x := 0.0
		for k, v := range layer {
			if k > 0 {
				x += separation(&vertices[layer[k-1]], &vertices[v])
			}
			vertices[v].pos = x
		}
		for _, v := range layer {
			vertices[v].pos -= x / 2
		}
	}
	if maxLayer == 0 {
		return
	}
	desiredBuf := make([]float64, maxLayer)
	weightBuf := make([]float64, maxLayer)
	gapBuf := make([]float64, maxLayer)
	offsetBuf := make([]float64, maxLayer)
	blocksBuf := make([]isoBlock, 0, maxLayer)

	const (
		alignUp = iota
		alignDown
		alignBoth
	)
	align := func(layer []int, dir int) {
		n := len(layer)
		if n == 0 {
			return
		}
		desired := desiredBuf[:n]
		weight := weightBuf[:n]
		gap := gapBuf[:n]
		for k, v := range layer {
			vx := &vertices[v]
			sum, cnt := 0.0, 0
			if dir != alignDown {
				for _, u := range vx.up {
					sum += vertices[u].pos
				}
				cnt += len(vx.up)
			}
			if dir != alignUp {
				for _, u := range vx.down {
					sum += vertices[u].pos
				}
				cnt += len(vx.down)
			}
			if cnt > 0 {
				desired[k] = sum / float64(cnt)
				w := float64(cnt)
				if vx.dummy {
					w *= 8
				}
				weight[k] = w
			} else {
				desired[k], weight[k] = vx.pos, .01
			}
			if k > 0 {
				gap[k-1] = separation(&vertices[layer[k-1]], vx)
			}
		}
		offset := offsetBuf[:n]
		offset[0] = 0
		for k := 1; k < n; k++ {
			offset[k] = offset[k-1] + gap[k-1]
		}
		blocks := blocksBuf[:0]
		for k := range n {
			b := isoBlock{desired[k] - offset[k], weight[k], 1}
			for len(blocks) > 0 && blocks[len(blocks)-1].value > b.value {
				p := blocks[len(blocks)-1]
				blocks = blocks[:len(blocks)-1]
				w := p.weight + b.weight
				b = isoBlock{(p.value*p.weight + b.value*b.weight) / w, w, p.count + b.count}
			}
			blocks = append(blocks, b)
		}
		idx := 0
		for _, b := range blocks {
			for range b.count {
				vertices[layer[idx]].pos = b.value + offset[idx]
				idx++
			}
		}
	}
	for iteration := range 8 {
		if iteration%2 == 0 {
			for r := 1; r < len(layers); r++ {
				align(layers[r], alignUp)
			}
		} else {
			for r := len(layers) - 2; r >= 0; r-- {
				align(layers[r], alignDown)
			}
		}
	}
	for range 2 {
		for _, layer := range layers {
			align(layer, alignBoth)
		}
	}
}

// isotonic returns the positions closest to desired, by weighted squared
// distance, that keep their order with at least gap[k] between positions k
// and k+1: pooling adjacent violators solves this exactly.
func isotonic(desired, weight, gap []float64) []float64 {
	n := len(desired)
	offset := make([]float64, n)
	for k := 1; k < n; k++ {
		offset[k] = offset[k-1] + gap[k-1]
	}
	blocks := make([]isoBlock, 0, n)
	for k := range n {
		b := isoBlock{desired[k] - offset[k], weight[k], 1}
		for len(blocks) > 0 && blocks[len(blocks)-1].value > b.value {
			p := blocks[len(blocks)-1]
			blocks = blocks[:len(blocks)-1]
			w := p.weight + b.weight
			b = isoBlock{(p.value*p.weight + b.value*b.weight) / w, w, p.count + b.count}
		}
		blocks = append(blocks, b)
	}
	out := make([]float64, 0, n)
	for _, b := range blocks {
		for range b.count {
			out = append(out, b.value+offset[len(out)])
		}
	}
	return out
}

type trackKey struct{ edge, step int }

type track struct{ index, count int }

// straighten chooses where each edge crosses each rank of its chain so that
// it bends as rarely as possible. A dummy may move within the corridor its
// neighbours leave, and an edge may end anywhere along a node's side that
// no other edge uses; edges sharing a side meet at its middle, as branches
// of one line. A straight run touching a node settles as near its middle,
// and any other as near its vertices' placed positions, as its corridors
// allow, without bending to reach the middle.
func straighten(vertices []vertex, layers [][]int, chains [][]int, totalChainLen int, gaps spacing) [][]float64 {
	clearance := gaps.edge * .75
	// side bounds the lines through a beside its neighbour b, on b's side.
	side := func(a, b *vertex) float64 {
		if b.dummy {
			return (a.pos + b.pos) / 2
		}
		if b.pos < a.pos {
			return b.pos + b.breadth/2 + clearance
		}
		return b.pos - b.breadth/2 - clearance
	}
	corridor := func(v int, edges int) (float64, float64) {
		vx := &vertices[v]
		if !vx.dummy {
			if edges > 1 {
				return vx.pos, vx.pos
			}
			inset := min(vx.breadth/2, portInset)
			return vx.pos - vx.breadth/2 + inset, vx.pos + vx.breadth/2 - inset
		}
		lo, hi := math.Inf(-1), math.Inf(1)
		layer := layers[vx.rank]
		if k := vx.index; k > 0 {
			lo = side(vx, &vertices[layer[k-1]])
			if vertices[layer[k-1]].dummy {
				lo += gaps.edge / 4
			}
		}
		if k := vx.index; k+1 < len(layer) {
			hi = side(vx, &vertices[layer[k+1]])
			if vertices[layer[k+1]].dummy {
				hi -= gaps.edge / 4
			}
		}
		return min(lo, vx.pos), max(hi, vx.pos)
	}
	lines := make([][]float64, len(chains))
	xsSlab := make([]float64, totalChainLen)
	slabOff := 0
	for i, chain := range chains {
		if chain == nil {
			continue
		}
		xs := xsSlab[slabOff : slabOff+len(chain)]
		slabOff += len(chain)
		begin := 0
		var lo, hi float64
		settle := func(end int) {
			// A run that leaves or reaches a node lines up with its
			// middle where its corridors allow, so lines meet nodes as
			// they meet the nodes around them; others follow their
			// dummies.
			sum, n := 0.0, 0
			for k, v := range chain[begin:end] {
				if j := begin + k; !vertices[v].dummy && (j == 0 || j == len(chain)-1) {
					sum, n = sum+vertices[v].pos, n+1
				}
			}
			if n == 0 {
				for _, v := range chain[begin:end] {
					sum += vertices[v].pos
				}
				n = end - begin
			}
			x := math.Max(lo, math.Min(sum/float64(n), hi))
			for k := begin; k < end; k++ {
				xs[k] = x
			}
		}
		for j, v := range chain {
			edges := 0
			switch j {
			case 0:
				edges = len(vertices[v].down)
			case len(chain) - 1:
				edges = len(vertices[v].up)
			}
			l, h := corridor(v, edges)
			if j > 0 && (l > hi || h < lo) {
				settle(j)
				begin = j
			}
			if j == begin {
				lo, hi = l, h
			} else {
				lo, hi = max(lo, l), min(hi, h)
			}
		}
		settle(len(chain))
		lines[i] = xs
	}
	return lines
}

// assignTracks spreads the cross-rank runs of edges between each pair of
// ranks over separate tracks wherever they would overlap. Runs that branch
// from a node's shared side share a track, as do runs of one style that
// meet at a node's shared side, as branches of one line, and runs of the
// two styles that reach that side from either hand.
func assignTracks(vertices []vertex, numRanks int, chains [][]int, lines [][]float64, edges []layoutEdge, real, totalChainLen int) [][]track {
	type run struct {
		key    trackKey
		lo, hi float64
		owner  int
		next   int
	}
	rankCount := make([]int, numRanks)
	totalRuns := 0
	for i, chain := range chains {
		for j := 1; j < len(chain); j++ {
			if math.Abs(lines[i][j-1]-lines[i][j]) >= .5 {
				rankCount[vertices[chain[j-1]].rank]++
				totalRuns++
			}
		}
	}
	trackSlab := make([]track, totalChainLen)
	out := make([][]track, len(chains))
	slabOff := 0
	for i, chain := range chains {
		if chain == nil {
			continue
		}
		out[i] = trackSlab[slabOff : slabOff+len(chain)]
		slabOff += len(chain)
	}
	if totalRuns == 0 {
		return out
	}
	rankOff := make([]int, numRanks+1)
	for r := range numRanks {
		rankOff[r+1] = rankOff[r] + rankCount[r]
	}
	allRuns := make([]run, totalRuns)
	rankCur := make([]int, numRanks)
	copy(rankCur, rankOff[:numRanks])
	for i, chain := range chains {
		for j := 1; j < len(chain); j++ {
			a, b := chain[j-1], chain[j]
			xa, xb := lines[i][j-1], lines[i][j]
			if math.Abs(xa-xb) < .5 {
				continue
			}
			owner := 3*real + i
			switch {
			case a < real && len(vertices[a].down) > 1:
				owner = a
			case b < real && len(vertices[b].up) > 1:
				owner = real + 2*b
				if edges[i].dashed {
					owner++
				}
			}
			lo, hi := min(xa, xb), max(xa, xb)
			r := vertices[a].rank
			idx := rankCur[r]
			allRuns[idx] = run{key: trackKey{i, j}, lo: lo, hi: hi, owner: owner, next: -1}
			rankCur[r] = idx + 1
		}
	}
	type group struct {
		owner   int
		lo, hi  float64
		head    int
		trackID int
	}
	// into is the node whose shared side an owner's runs meet at, or
	// -1: groups of both styles meeting there from either side share a
	// track, so they join it in one place rather than one turning down
	// into the other.
	into := func(o int) int {
		if o >= real && o < 3*real {
			return (o - real) / 2
		}
		return -1
	}
	var groups []group
	var orderIdx []int
	var ends []float64
	var lasts []int
	maxOwner := 3*real + len(chains)
	ownerGroup := make([]int, maxOwner)
	ownerStamp := make([]int, maxOwner)
	stamp := 0
	for r := range numRanks {
		runs := allRuns[rankOff[r]:rankOff[r+1]]
		if len(runs) == 0 {
			continue
		}
		groups = groups[:0]
		stamp++
		for idx := range runs {
			rr := &runs[idx]
			o := rr.owner
			if ownerStamp[o] != stamp {
				gi := len(groups)
				ownerStamp[o] = stamp
				ownerGroup[o] = gi
				groups = append(groups, group{owner: o, lo: rr.lo, hi: rr.hi, head: idx})
			} else {
				g := &groups[ownerGroup[o]]
				g.lo, g.hi = min(g.lo, rr.lo), max(g.hi, rr.hi)
				rr.next = g.head
				g.head = idx
			}
		}
		orderIdx = orderIdx[:0]
		for gi := range groups {
			orderIdx = append(orderIdx, gi)
		}
		slices.SortFunc(orderIdx, func(a, b int) int {
			return cmp.Or(cmp.Compare(groups[a].lo, groups[b].lo), cmp.Compare(groups[a].owner, groups[b].owner))
		})
		ends = ends[:0]
		lasts = lasts[:0]
		for _, gi := range orderIdx {
			g := &groups[gi]
			k := -1
			for ei, end := range ends {
				if end < g.lo {
					k = ei
					break
				}
			}
			if k < 0 && into(g.owner) >= 0 {
				for ei, end := range ends {
					if math.Abs(end-g.lo) < .5 {
						if into(lasts[ei]) == into(g.owner) {
							k = ei
						}
						break
					}
				}
			}
			if k < 0 {
				k = len(ends)
				ends, lasts = append(ends, 0), append(lasts, 0)
			}
			ends[k], lasts[k] = g.hi, g.owner
			g.trackID = k
		}
		numTracks := len(ends)
		for gi := range groups {
			t := track{groups[gi].trackID, numTracks}
			for idx := groups[gi].head; idx >= 0; idx = runs[idx].next {
				key := runs[idx].key
				out[key.edge][key.step] = t
			}
		}
	}
	return out
}

// simplify drops points that continue a straight run, in place.
func simplify(points []point) []point {
	out := points[:0]
	for _, p := range points {
		if len(out) > 0 && math.Abs(out[len(out)-1].x-p.x) < .01 && math.Abs(out[len(out)-1].y-p.y) < .01 {
			continue
		}
		if len(out) >= 2 {
			a, b := out[len(out)-2], out[len(out)-1]
			if (math.Abs(a.x-b.x) < .01 && math.Abs(b.x-p.x) < .01) || (math.Abs(a.y-b.y) < .01 && math.Abs(b.y-p.y) < .01) {
				out[len(out)-1] = p
				continue
			}
		}
		out = append(out, p)
	}
	return out
}
