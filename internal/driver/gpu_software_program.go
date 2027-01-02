package driver

import (
	"math"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// A compiled shader is a flat list of instructions over scalar registers. compileSoftStage lowers a stage of a shaderir.Program into it when its pipeline is created, with functions inlined, vectors, matrices, structs and arrays taken apart into scalars, types known and constants decoded, and softExec runs it.
//
// Every register holds one 32-bit scalar for each of softLanes invocations, and an instruction computes all of them before the next one runs, so what it costs to decode one is shared by many vertices or fragments. Fragments come as whole 2x2 quads when a draw needs derivatives, whose lanes 4k to 4k+3 are neighbours in one register, so a derivative reads them there. Where invocations take different branches, a mask holds those that run.
//
// The tree walker (irVM) defines what a shader computes: a program gives the same bits, whatever payload a NaN carries, which TestCompiledShadersMatchTreeWalker checks for every shader in the repository. What the compiler does not cover, the tree walker runs. An instruction therefore keeps the tree walker's Go expression where the compiler could fuse a product and a sum into one rounding.

// softLanes is how many invocations a compiled vertex or fragment shader runs at once: whole quads, and no more than a mask has bits.
const softLanes = 32

type softOp uint8

const (
	opNone softOp = iota
	// Floats.
	opAddF
	opSubF
	opMulF
	opDivF
	opNegF
	opMinF
	opMaxF
	opClampF
	opMixF
	opSmoothF
	opStepF
	opModF
	// opMaddF is c + a*b, a term of a dot or matrix product, fused where the target fuses it.
	opMaddF
	// opDot2F is a*b + c*e and opDot3F that plus x*y, summed in this order from 0.
	opDot2F
	opDot3F
	// opCrossF is a*b - c*e, a component of a cross product.
	opCrossF
	// opReflectF is a - 2*b*c.
	opReflectF
	// opInvLenF is what normalize multiplies by, from the sum of squares a.
	opInvLenF
	opRefractK
	opRefractS
	opAbsF
	opFloorF
	opCeilF
	opFractF
	opTruncF
	opRoundF
	opSignF
	opSqrtF
	opInvSqrtF
	opSinF
	opCosF
	opTanF
	opAsinF
	opAcosF
	opAtanF
	opAtan2F
	opExpF
	opExp2F
	opLogF
	opLog2F
	opSinhF
	opCoshF
	opTanhF
	opPowF
	opDet
	// Integers. What a sign does not change is one instruction for both.
	opAddU
	opSubU
	opMulU
	opDivI
	opDivU
	opModI
	opModU
	opAndU
	opOrU
	opXorU
	opNotU
	opShlU
	opShrI
	opShrU
	opNegI
	opAbsI
	opSignI
	opMinI
	opMinU
	opMaxI
	opMaxU
	// Conversions.
	opFToI
	opFToU
	opIToF
	opUToF
	opFBits
	opUBits
	// Comparisons and choices; a bool is 0 or 1.
	opLtF
	opLeF
	opEqF
	opNeF
	opLtI
	opLeI
	opLtU
	opLeU
	opEqU
	opNeU
	opNot
	opSelF
	opSelU
	// opPickF and opPickU read the register an index names out of a list.
	opPickF
	opPickU
	// Moves write only the lanes that run.
	opMovF
	opMovU
	// Memory.
	opAddr
	opLoadF
	opLoadU
	opStoreF
	opStoreU
	opArrayLen
	opAtomic
	opBarrier
	// Textures and derivatives.
	opSample
	opTexLoad
	opTexSize
	opTexStore
	opDeriv
	// Control.
	opIf
	opElse
	opEndIf
	opLoop
	opLoopTest
	opLoopCount
	opLoopEnd
	opBreak
	opContinue
	opFunc
	opReturn
	opFuncEnd
	opDiscard

	softOpCount
)

// softOpInfo describes an instruction's operands: the register file of its result and of its operands a, b, c and e, f for floats and u for the rest.
type softOpInfo struct {
	dst byte
	src string
	// pure reports that the result depends on the operands alone, so that it may be computed once for all invocations where they are the same for all, and dropped where nothing reads it.
	pure bool
	// cost is what a lane costs beside an addition, for choosing between a branch and computing both sides.
	cost uint8
}

var softOps = func() (t [softOpCount]softOpInfo) {
	pure := func(dst byte, src string, cost uint8, ops ...softOp) {
		for _, op := range ops {
			t[op] = softOpInfo{dst: dst, src: src, pure: true, cost: cost}
		}
	}
	pure('f', "ff", 1, opAddF, opSubF, opMulF, opMinF, opMaxF, opStepF)
	pure('f', "ff", 3, opDivF)
	pure('f', "ff", 8, opModF, opAtan2F)
	pure('f', "ff", 30, opPowF)
	pure('f', "fff", 1, opMaddF)
	pure('f', "fff", 2, opClampF, opMixF, opReflectF)
	pure('f', "fff", 4, opSmoothF)
	pure('f', "ffff", 2, opCrossF, opDot2F)
	pure('f', "ffffff", 3, opDot3F)
	pure('f', "ff", 4, opRefractK)
	pure('f', "fff", 4, opRefractS)
	pure('f', "f", 1, opNegF, opAbsF, opFloorF, opCeilF, opFractF, opTruncF, opRoundF, opSignF)
	pure('f', "f", 4, opInvLenF, opSqrtF, opInvSqrtF)
	pure('f', "f", 20, opSinF, opCosF, opTanF, opAsinF, opAcosF, opAtanF, opExpF, opExp2F, opLogF, opLog2F, opSinhF, opCoshF, opTanhF)
	pure('f', "", 20, opDet)
	pure('u', "uu", 1, opAddU, opSubU, opMulU, opAndU, opOrU, opXorU, opShlU, opShrI, opShrU, opMinI, opMinU, opMaxI, opMaxU)
	pure('u', "uu", 4, opDivI, opDivU, opModI, opModU)
	pure('u', "u", 1, opNotU, opNegI, opAbsI, opSignI, opNot)
	pure('u', "f", 1, opFToI, opFToU, opFBits)
	pure('f', "u", 1, opIToF, opUToF, opUBits)
	pure('u', "ff", 1, opLtF, opLeF, opEqF, opNeF)
	pure('u', "uu", 1, opLtI, opLeI, opLtU, opLeU, opEqU, opNeU)
	pure('f', "uff", 1, opSelF)
	pure('u', "uuu", 1, opSelU)
	pure('f', "u", 3, opPickF)
	pure('u', "u", 3, opPickU)
	pure('u', "uu", 1, opAddr)
	pure('f', "u", 2, opLoadF)
	pure('u', "u", 2, opLoadU)
	pure('u', "", 2, opArrayLen)
	t[opMovF] = softOpInfo{dst: 'f', src: "f"}
	t[opMovU] = softOpInfo{dst: 'u', src: "u"}
	t[opStoreF] = softOpInfo{src: "uf"}
	t[opStoreU] = softOpInfo{src: "uu"}
	t[opDeriv] = softOpInfo{dst: 'f', src: "f", cost: 4}
	t[opIf] = softOpInfo{src: "u"}
	t[opLoopTest] = softOpInfo{dst: 'u', src: "uu"}
	t[opLoopCount] = softOpInfo{dst: 'u'}
	return t
}()

// softIns is one instruction. Its registers are numbered as they are lowered and then become offsets into softExec's register files; -1 is none.
type softIns struct {
	op         softOp
	n          uint8
	d          int32
	a, b, c, e int32
	// x is a jump's target, or the index of what the instruction needs besides registers: a binding's slot, a list, an address or a texture access. It is a fifth register for an instruction of that many.
	x int32
	// y is a byte offset in a buffer, the mask frame a jump leaves, or a sixth register.
	y int32
}

// softAddr is opAddr's step of an address: index a, of an integer that signed tells the sign of, times stride is added to address b, or to 0. An index below 0, or from limit on when there is one, makes the address softBadAddr, where every load gives 0.
type softAddr struct {
	stride, limit int64
	signed        bool
}

const softBadAddr = math.MaxUint32

// softLoopTest is the condition a counting loop with bounds known only when it runs starts each pass with: its counter, from a on in steps of step, compared with b.
type softLoopTest struct {
	op     shaderir.Op
	step   int64
	signed bool
}

// softTexAccess is what a texture instruction reads and writes. Registers that hold integers are in the u file, as their kinds say.
type softTexAccess struct {
	fn        shaderir.BuiltinFunc
	tex, samp int32
	// pair is the place of tex and samp in the stage's pairs.
	pair      int32
	coord     [3]int32
	coordKind shaderir.BasicType
	// args are the first components of the arguments after the coordinates: an array's layer, a level, bias or reference depth.
	args     [3]int32
	argKinds [3]shaderir.BasicType
	// ddx, ddy are textureSampleGrad's gradients, and off an integer offset.
	ddx, ddy, off [3]int32
	// val is textureStore's color.
	val [4]int32
	// out are the registers of the result, floats, or integers for textureDimensions; -1 for a component nothing reads.
	out [4]int32
}

// softAtomic is an atomic operation on a scalar of a buffer at address a and offset y of slot x.
type softAtomic struct {
	fn     shaderir.BuiltinFunc
	signed bool
	val    int32
	val2   int32
	// changed is where atomicCompareExchangeWeak says whether it stored.
	changed int32
}

// softInput fills register reg with an input of the stage before the program runs. The stage says what src counts: see softFragPos and softVertexIndex.
type softInput struct {
	src int32
	reg int32
	// file is the register's.
	file byte
	// interp is how a varying is interpolated, none a varying of integers that is, which has no value.
	interp shaderir.Interpolation
	none   bool
}

// Inputs of a fragment: its position's four components, whether its triangle faces the front, then four for each varying.
const (
	softFragPos     = 0
	softFragFront   = 4
	softFragVarying = 5
)

// Inputs of a vertex: its index and instance, then four for each attribute.
const (
	softVertexIndex    = 0
	softVertexInstance = 1
	softVertexAttr     = 2
)

// Inputs of a compute invocation.
const (
	softComputeGlobal     = 0
	softComputeLocal      = 3
	softComputeGroup      = 6
	softComputeNumGroups  = 9
	softComputeLocalIndex = 12
	softComputeInputs     = 13
)

// softConst is a constant and the register that holds it, or, among splats, the register of a value computed once a draw.
type softConst struct {
	reg  int32
	file byte
	bits uint32
}

// softBuf is a buffer a program reads or writes: a binding, or a workgroup variable.
type softBuf struct {
	binding   int
	workgroup bool
}

// softTexPair is a texture and the sampler it is read through, as bindings. samp is negative where there is none.
type softTexPair struct {
	tex, samp int32
}

// softStage is a compiled shader stage. It is read-only once made, so any number of softExecs run it at once.
type softStage struct {
	lanes  int
	consts []softConst
	// uniform runs once a draw or dispatch, on one lane, and splats are the registers of its results that code reads, which are then copied to every lane.
	uniform []softIns
	splats  []softConst
	code    []softIns
	inputs  []softInput
	// outs are the registers of the stage's outputs, four to each, or -1 for a component it lacks. A vertex shader's are its position and varyings, a fragment shader's those of FragmentOutputs, or the color it returns when there are none.
	outs []int32
	// outFile is outs' register files.
	outFile       []byte
	floats, uints int
	frames        int
	bufs          []softBuf
	addrs         []softAddr
	tests         []softLoopTest
	texs          []softTexAccess
	// pairs are the different textures and samplers of texs, which a draw looks up once each.
	pairs   []softTexPair
	atomics []softAtomic
	lists   [][]int32

	pool sync.Pool
}
