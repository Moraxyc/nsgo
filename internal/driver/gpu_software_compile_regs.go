package driver

import (
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// finish turns what lowering wrote into code to run: with its moves in place, without what nothing reads, and with every register in its file.
func (c *softCompiler) finish() {
	c.label2index()
	c.sweep()
	c.compact()
	c.place()
	c.out.frames = int(c.frames)
	for i := range c.out.texs {
		t := &c.out.texs[i]
		pair := softTexPair{t.tex, t.samp}
		k := slices.Index(c.out.pairs, pair)
		if k < 0 {
			k = len(c.out.pairs)
			c.out.pairs = append(c.out.pairs, pair)
		}
		t.pair = int32(k)
	}
}

// label2index puts the pads' moves in the code and names the labels' new places.
func (c *softCompiler) label2index() {
	at := make([]int32, len(c.code)+1)
	n := len(c.code)
	for _, p := range c.pads {
		n += len(p)
	}
	code := make([]softIns, 0, n)
	for i := range c.code {
		at[i] = int32(len(code))
		if c.code[i].op != opNone {
			code = append(code, c.code[i])
		} else if p := c.code[i].x; p > 0 {
			code = append(code, c.pads[p-1]...)
		}
	}
	at[len(c.code)] = int32(len(code))
	c.labels[0] = int32(len(c.code))
	labels := make([]int32, len(c.labels))
	for l := range labels {
		to := c.labels[l]
		for to <= -2 {
			to = c.labels[-2-to]
		}
		labels[l] = -1
		if to >= 0 {
			labels[l] = at[to]
		}
	}
	c.code, c.labels = code, labels
}

// jumps calls fn with each label i jumps to.
func jumps(i *softIns, fn func(*int32)) {
	switch i.op {
	case opIf, opElse, opEndIf, opLoopTest, opBreak, opContinue, opReturn, opFuncEnd, opDiscard:
		fn(&i.x)
	case opLoopEnd:
		fn(&i.x)
		fn(&i.b)
	}
}

// sweep drops instructions whose results nothing reads, and ifs left without any.
func (c *softCompiler) sweep() {
	n := len(c.pre)
	all := slices.Concat(c.pre, c.code)
	// Register r's writers are writers[first[r]:first[r+1]].
	first := make([]int32, len(c.regs)+1)
	for i := range all {
		c.defs(&all[i], func(r *int32) { first[*r]++ })
	}
	sum := int32(0)
	for r, k := range first {
		sum += k
		first[r] = sum
	}
	writers := make([]int32, sum)
	for i := len(all) - 1; i >= 0; i-- {
		c.defs(&all[i], func(r *int32) {
			first[*r]--
			writers[first[*r]] = int32(i)
		})
	}
	kept := make([]bool, len(all))
	read := make([]bool, len(c.regs))
	var work []int32
	for {
		clear(kept)
		clear(read)
		need := func(r int32) {
			if r >= 0 && !read[r] {
				read[r] = true
				work = append(work, r)
			}
		}
		keep := func(i int32) {
			if !kept[i] {
				kept[i] = true
				c.uses(&all[i], func(r *int32) { need(*r) })
			}
		}
		for i := range all {
			if op := all[i].op; op != opNone && (softOps[op].dst == 0 && op != opSample && op != opTexLoad && op != opTexSize || op == opLoopTest) {
				keep(int32(i))
			}
		}
		for _, r := range c.out.outs {
			need(r)
		}
		for len(work) > 0 {
			r := work[len(work)-1]
			work = work[:len(work)-1]
			for _, i := range writers[first[r]:first[r+1]] {
				keep(i)
			}
		}
		// Results of a kept instruction that nothing reads need no register.
		dropped := false
		for i := range all {
			if !kept[i] {
				all[i].op = opNone
				continue
			}
			if all[i].op != opLoopTest || !read[max(all[i].d, 0)] {
				c.defs(&all[i], func(r *int32) {
					if !read[*r] {
						*r = -1
					}
				})
			}
		}
		// An if with nothing left in it goes, and with it, perhaps, what computed its condition.
		var open []int
		for i := n; i < len(all); i++ {
			switch all[i].op {
			case opNone, opElse:
			case opIf:
				open = append(open, i)
			case opEndIf:
				if k := len(open) - 1; k >= 0 && open[k] >= 0 {
					for j := open[k]; j <= i; j++ {
						all[j].op = opNone
					}
					dropped = true
					open = open[:k]
				} else {
					open = open[:max(k, 0)]
				}
			default:
				// Every if around this has something in it.
				for k := range open {
					open[k] = -1
				}
			}
		}
		if !dropped {
			break
		}
	}
	c.pre, c.code = all[:n:n], all[n:]
}

// compact drops the instructions that sweep did and turns labels into the places they name.
func (c *softCompiler) compact() {
	at := make([]int32, len(c.code)+1)
	n := int32(0)
	for i := range c.code {
		at[i] = n
		if c.code[i].op != opNone {
			n++
		}
	}
	at[len(c.code)] = n
	for i := range c.code {
		op := c.code[i].op
		jumps(&c.code[i], func(x *int32) {
			to := c.labels[*x]
			if to < 0 {
				refuse("a jump to nowhere")
			}
			*x = at[to]
			if op == opIf && to < int32(len(c.code)) && c.code[to].op == opElse {
				// Lanes that all take the else branch start it past the instruction that ends the then branch.
				*x++
			}
		})
	}
	dropped := func(i softIns) bool { return i.op == opNone }
	c.code = slices.DeleteFunc(c.code, dropped)
	c.pre = slices.DeleteFunc(c.pre, dropped)
}

// softLife is how long a register holds a value that is still read, in half instructions: an instruction reads its operands at twice its index and writes its result right after.
type softLife struct {
	reg        int32
	start, end int
}

// softUnused is the start of a life that has none. An input's may begin at -1.
const softUnused = -2

// place gives registers their places in the files: a constant or draw-uniform value one of its own, any other one that no other needs at the time.
func (c *softCompiler) place() {
	st := c.out
	n := len(c.pre)
	all := slices.Concat(c.pre, c.code)
	life := make([]softLife, len(c.regs))
	for r := range life {
		life[r] = softLife{reg: int32(r), start: softUnused}
	}
	touch := func(r int32, at int) {
		l := &life[r]
		if l.start == softUnused {
			l.start, l.end = at, at
		}
		l.start, l.end = min(l.start, at), max(l.end, at)
	}
	last := 2 * len(all)
	for src, r := range c.inputs {
		_ = src
		touch(r, 2*n-1)
	}
	var loops [][2]int
	var open []int
	inCode := make([]bool, len(c.regs))
	for i := range all {
		c.uses(&all[i], func(r *int32) {
			touch(*r, 2*i)
			inCode[*r] = inCode[*r] || i >= n
		})
		write := 2*i + 1
		switch all[i].op {
		case opSample, opTexLoad, opTexSize, opAtomic, opDeriv:
			// These read lanes after they wrote others.
			write = 2 * i
		}
		c.defs(&all[i], func(r *int32) { touch(*r, write) })
		switch all[i].op {
		case opLoop:
			open = append(open, i)
		case opLoopEnd:
			loops = append(loops, [2]int{2 * open[len(open)-1], 2*i + 1})
			open = open[:len(open)-1]
		}
	}
	for _, r := range st.outs {
		if r >= 0 {
			touch(r, last)
			inCode[r] = true
		}
	}
	// What a loop reads from before it, or leaves for after it, lasts through every pass.
	for again := true; again; {
		again = false
		for _, lp := range loops {
			for r := range life {
				l := &life[r]
				if l.start == softUnused || l.end < lp[0] || l.start > lp[1] || l.start >= lp[0] && l.end <= lp[1] {
					continue
				}
				if s, e := min(l.start, lp[0]), max(l.end, lp[1]); s != l.start || e != l.end {
					l.start, l.end = s, e
					again = true
				}
			}
		}
	}
	order := make([]softLife, 0, len(life))
	for r, l := range life {
		if l.start == softUnused {
			continue
		}
		if v := c.regs[r]; v.known {
			l.start, l.end = -1, math.MaxInt
		} else if v.uniform && inCode[r] {
			l.end = math.MaxInt
		}
		order = append(order, l)
	}
	slices.SortStableFunc(order, func(a, b softLife) int { return a.start - b.start })
	// What ends first gives its place back first.
	ending := slices.Clone(order)
	slices.SortStableFunc(ending, func(a, b softLife) int { return a.end - b.end })
	files := map[byte]*struct {
		free []int32
		n    int32
	}{'f': {}, 'u': {}}
	to := make([]int32, len(c.regs))
	for _, l := range order {
		// Whatever ended by now started before l, so it has its place.
		for ; ending[0].end < l.start; ending = ending[1:] {
			o := files[c.regs[ending[0].reg].file]
			o.free = append(o.free, to[ending[0].reg])
		}
		f := files[c.regs[l.reg].file]
		if k := len(f.free) - 1; k >= 0 {
			to[l.reg] = f.free[k]
			f.free = f.free[:k]
		} else {
			to[l.reg] = f.n
			f.n++
		}
	}
	lanes := int32(st.lanes)
	st.floats, st.uints = int(files['f'].n), int(files['u'].n)
	set := func(r *int32) { *r = to[*r] * lanes }
	for r, v := range c.regs {
		if life[r].start == softUnused {
			continue
		}
		switch {
		case v.known:
			st.consts = append(st.consts, softConst{reg: to[r] * lanes, file: v.file, bits: v.bits})
		case v.uniform && inCode[r]:
			st.splats = append(st.splats, softConst{reg: to[r] * lanes, file: v.file})
		}
	}
	lists := st.lists
	st.lists = make([][]int32, len(lists))
	for i := range all {
		c.defs(&all[i], set)
		switch all[i].op {
		case opPickF, opPickU, opDet:
			x := all[i].x
			if all[i].a >= 0 {
				set(&all[i].a)
			}
			if st.lists[x] == nil {
				for _, r := range lists[x] {
					st.lists[x] = append(st.lists[x], to[r]*lanes)
				}
			}
		default:
			c.uses(&all[i], set)
		}
	}
	// A move between two registers in one place is none.
	for i := range all {
		if op := all[i].op; (op == opMovF || op == opMovU) && all[i].d == all[i].a {
			all[i].op = opNone
		}
	}
	st.uniform = slices.DeleteFunc(all[:n:n], func(i softIns) bool { return i.op == opNone })
	c.code = all[n:]
	c.dropMoves()
	for src, r := range c.inputs {
		if life[r].end > 2*n-1 {
			in := softInput{src: src, reg: to[r] * lanes, file: c.regs[r].file}
			if c.kind == softFragment && src >= softFragVarying {
				in.interp = varyingInterp(c.p, int(src-softFragVarying)/4)
				in.none = in.file == 'u' && in.interp != shaderir.InterpFlat
			}
			st.inputs = append(st.inputs, in)
		}
	}
	slices.SortFunc(st.inputs, func(a, b softInput) int { return int(a.src - b.src) })
	for i, r := range st.outs {
		if r >= 0 {
			st.outs[i] = to[r] * lanes
		}
	}
}

// dropMoves drops the moves that place found to do nothing from the code, whose jumps already name instructions.
func (c *softCompiler) dropMoves() {
	at := make([]int32, len(c.code)+1)
	n := int32(0)
	for i := range c.code {
		at[i] = n
		if c.code[i].op != opNone {
			n++
		}
	}
	at[len(c.code)] = n
	c.code = slices.DeleteFunc(c.code, func(i softIns) bool { return i.op == opNone })
	for i := range c.code {
		jumps(&c.code[i], func(x *int32) { *x = at[*x] })
	}
	c.out.code = c.code
}
