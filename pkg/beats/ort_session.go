package beats

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	ortAPIVTableSize = 102

	ortSlotGetErrorMessage                = 2
	ortSlotCreateEnv                      = 3
	ortSlotCreateSessionFromArray         = 8
	ortSlotRun                            = 9
	ortSlotCreateSessionOptions           = 10
	ortSlotSetSessionGraphOptLevel        = 23
	ortSlotSetIntraOpNumThreads           = 24
	ortSlotSetInterOpNumThreads           = 25
	ortSlotSessionGetInputCount           = 30
	ortSlotSessionGetOutputCount          = 31
	ortSlotSessionGetInputName            = 36
	ortSlotSessionGetOutputName           = 37
	ortSlotCreateTensorWithDataAsOrtValue = 49
	ortSlotGetTensorMutableData           = 51
	ortSlotGetTensorElementType           = 60
	ortSlotGetDimensionsCount             = 61
	ortSlotGetDimensions                  = 62
	ortSlotGetTensorShapeElementCount     = 64
	ortSlotGetTensorTypeAndShape          = 65
	ortSlotCreateCPUMemoryInfo            = 69
	ortSlotAllocatorFree                  = 76
	ortSlotGetAllocatorWithDefaultOptions = 78
	ortSlotReleaseEnv                     = 92
	ortSlotReleaseStatus                  = 93
	ortSlotReleaseMemoryInfo              = 94
	ortSlotReleaseSession                 = 95
	ortSlotReleaseValue                   = 96
	ortSlotReleaseTensorTypeAndShapeInfo  = 99
	ortSlotReleaseSessionOptions          = 100

	ortLogLevelError    int32  = 3
	ortGraphOptEnable   int32  = 99
	ortAllocatorArena   int32  = 1
	ortMemTypeDefault   int32  = 0
	ortElemTypeFloat    int32  = 1
	ortElemTypeInt64    int32  = 7
	ortIntraOpThreads   int32  = 1
	ortInterOpThreads   int32  = 1
	ortTensorRankTwo    int    = 2
	ortTensorRankThree  int    = 3
	ortBinaryClassCount int64  = 2
	ortInt64ByteSize    int    = 8
	ortMaxNameBytes     int    = 4096
	ortAPIVer17         uint32 = 17
	ortAPIVer14         uint32 = 14
	ortAPIVer10         uint32 = 10
	ortAPIVer1          uint32 = 1
)

// FindORTLibrary resolves the path to libonnxruntime (or onnxruntime.dll) from an explicit
// path, environment overrides, or standard OS locations. Returns "" if none can be opened.
func FindORTLibrary(explicit string) string {
	candidates := make([]string, 0, ortAPIVer10)
	addCand := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" && !slices.Contains(candidates, p) {
			candidates = append(candidates, p)
		}
	}
	addCand(explicit)
	addCand(os.Getenv("NOVEL_BEATS_ORT_LIB"))
	addCand(os.Getenv("ONNXRUNTIME_SHARED_LIBRARY_PATH"))
	for _, p := range defaultORTLibCandidates() {
		addCand(p)
	}
	for _, cand := range candidates {
		if h, err := openSharedLib(cand); err == nil {
			_ = closeSharedLib(h)
			return cand
		}
	}
	return ""
}

type ortFuncs struct {
	getErrorMessage                func(status uintptr) string
	createEnv                      func(logLevel int32, logID string, out *uintptr) uintptr
	createSessionFromArray         func(env uintptr, data unsafe.Pointer, dataLen uintptr, opts uintptr, out *uintptr) uintptr
	run                            func(sess uintptr, runOpts uintptr, inNames unsafe.Pointer, inputs unsafe.Pointer, inLen uintptr, outNames unsafe.Pointer, outLen uintptr, outputs unsafe.Pointer) uintptr
	createSessionOptions           func(out *uintptr) uintptr
	setSessionGraphOptLevel        func(opts uintptr, level int32) uintptr
	setIntraOpNumThreads           func(opts uintptr, threads int32) uintptr
	setInterOpNumThreads           func(opts uintptr, threads int32) uintptr
	sessionGetInputCount           func(sess uintptr, out *uintptr) uintptr
	sessionGetOutputCount          func(sess uintptr, out *uintptr) uintptr
	sessionGetInputName            func(sess uintptr, idx uintptr, alloc uintptr, out **byte) uintptr
	sessionGetOutputName           func(sess uintptr, idx uintptr, alloc uintptr, out **byte) uintptr
	createTensorWithDataAsOrtValue func(memInfo uintptr, data unsafe.Pointer, dataBytes uintptr, shape unsafe.Pointer, shapeLen uintptr, elemType int32, out *uintptr) uintptr
	getTensorMutableData           func(val uintptr, out *unsafe.Pointer) uintptr
	getTensorElementType           func(info uintptr, out *int32) uintptr
	getDimensionsCount             func(info uintptr, out *uintptr) uintptr
	getDimensions                  func(info uintptr, dims unsafe.Pointer, dimsLen uintptr) uintptr
	getTensorShapeElementCount     func(info uintptr, out *uintptr) uintptr
	getTensorTypeAndShape          func(val uintptr, out *uintptr) uintptr
	createCPUMemoryInfo            func(allocType int32, memType int32, out *uintptr) uintptr
	allocatorFree                  func(alloc uintptr, ptr unsafe.Pointer) uintptr
	getAllocatorWithDefaultOptions func(out *uintptr) uintptr
	releaseEnv                     func(env uintptr)
	releaseStatus                  func(status uintptr)
	releaseMemoryInfo              func(mem uintptr)
	releaseSession                 func(sess uintptr)
	releaseValue                   func(val uintptr)
	releaseTensorTypeAndShapeInfo  func(info uintptr)
	releaseSessionOptions          func(opts uintptr)
}

func bindORTFuncs(tbl *[ortAPIVTableSize]uintptr) ortFuncs {
	var fn ortFuncs
	purego.RegisterFunc(&fn.getErrorMessage, tbl[ortSlotGetErrorMessage])
	purego.RegisterFunc(&fn.createEnv, tbl[ortSlotCreateEnv])
	purego.RegisterFunc(&fn.createSessionFromArray, tbl[ortSlotCreateSessionFromArray])
	purego.RegisterFunc(&fn.run, tbl[ortSlotRun])
	purego.RegisterFunc(&fn.createSessionOptions, tbl[ortSlotCreateSessionOptions])
	purego.RegisterFunc(&fn.setSessionGraphOptLevel, tbl[ortSlotSetSessionGraphOptLevel])
	purego.RegisterFunc(&fn.setIntraOpNumThreads, tbl[ortSlotSetIntraOpNumThreads])
	purego.RegisterFunc(&fn.setInterOpNumThreads, tbl[ortSlotSetInterOpNumThreads])
	purego.RegisterFunc(&fn.sessionGetInputCount, tbl[ortSlotSessionGetInputCount])
	purego.RegisterFunc(&fn.sessionGetOutputCount, tbl[ortSlotSessionGetOutputCount])
	purego.RegisterFunc(&fn.sessionGetInputName, tbl[ortSlotSessionGetInputName])
	purego.RegisterFunc(&fn.sessionGetOutputName, tbl[ortSlotSessionGetOutputName])
	purego.RegisterFunc(&fn.createTensorWithDataAsOrtValue, tbl[ortSlotCreateTensorWithDataAsOrtValue])
	purego.RegisterFunc(&fn.getTensorMutableData, tbl[ortSlotGetTensorMutableData])
	purego.RegisterFunc(&fn.getTensorElementType, tbl[ortSlotGetTensorElementType])
	purego.RegisterFunc(&fn.getDimensionsCount, tbl[ortSlotGetDimensionsCount])
	purego.RegisterFunc(&fn.getDimensions, tbl[ortSlotGetDimensions])
	purego.RegisterFunc(&fn.getTensorShapeElementCount, tbl[ortSlotGetTensorShapeElementCount])
	purego.RegisterFunc(&fn.getTensorTypeAndShape, tbl[ortSlotGetTensorTypeAndShape])
	purego.RegisterFunc(&fn.createCPUMemoryInfo, tbl[ortSlotCreateCPUMemoryInfo])
	purego.RegisterFunc(&fn.allocatorFree, tbl[ortSlotAllocatorFree])
	purego.RegisterFunc(&fn.getAllocatorWithDefaultOptions, tbl[ortSlotGetAllocatorWithDefaultOptions])
	purego.RegisterFunc(&fn.releaseEnv, tbl[ortSlotReleaseEnv])
	purego.RegisterFunc(&fn.releaseStatus, tbl[ortSlotReleaseStatus])
	purego.RegisterFunc(&fn.releaseMemoryInfo, tbl[ortSlotReleaseMemoryInfo])
	purego.RegisterFunc(&fn.releaseSession, tbl[ortSlotReleaseSession])
	purego.RegisterFunc(&fn.releaseValue, tbl[ortSlotReleaseValue])
	purego.RegisterFunc(&fn.releaseTensorTypeAndShapeInfo, tbl[ortSlotReleaseTensorTypeAndShapeInfo])
	purego.RegisterFunc(&fn.releaseSessionOptions, tbl[ortSlotReleaseSessionOptions])
	return fn
}

func (f *ortFuncs) checkStatus(status uintptr, op string) error {
	if status == 0 {
		return nil
	}
	msg := f.getErrorMessage(status)
	f.releaseStatus(status)
	return fmt.Errorf("beats: onnxruntime %s: %s", op, msg)
}

type ortRunner struct {
	mu          sync.Mutex
	libHandle   uintptr
	fn          ortFuncs
	env         uintptr
	sessionOpts uintptr
	session     uintptr
	memInfo     uintptr
	inputNames  []string
	outputName  string
	closed      bool
}

func newORTRunner(modelPath, explicitORTLib string) (*ortRunner, error) {
	modelBytes, err := os.ReadFile(modelPath)
	if err != nil {
		return nil, fmt.Errorf("beats: read onnx model %q: %w", modelPath, err)
	}
	if len(modelBytes) == 0 {
		return nil, fmt.Errorf("beats: onnx model %q is empty", modelPath)
	}
	libPath := FindORTLibrary(explicitORTLib)
	if libPath == "" {
		return nil, errors.New("beats: libonnxruntime shared library not found")
	}
	handle, err := openSharedLib(libPath)
	if err != nil {
		return nil, fmt.Errorf("beats: load %q: %w", libPath, err)
	}
	r := &ortRunner{libHandle: handle}
	if err := r.initAPIAndSession(modelBytes); err != nil {
		_ = r.Close()
		return nil, err
	}
	return r, nil
}

func (r *ortRunner) initAPIAndSession(modelBytes []byte) error {
	sym, err := lookupSymbol(r.libHandle, "OrtGetApiBase")
	if err != nil {
		return fmt.Errorf("beats: resolve OrtGetApiBase: %w", err)
	}
	var getAPIBase func() *[ortTensorRankTwo]uintptr
	purego.RegisterFunc(&getAPIBase, sym)
	base := getAPIBase()
	if base == nil || base[0] == 0 {
		return errors.New("beats: OrtGetApiBase returned nil")
	}
	var getAPI func(version uint32) *[ortAPIVTableSize]uintptr
	purego.RegisterFunc(&getAPI, base[0])

	var tbl *[ortAPIVTableSize]uintptr
	for _, ver := range []uint32{ortAPIVer17, ortAPIVer14, ortAPIVer10, ortAPIVer1} {
		tbl = getAPI(ver)
		if tbl != nil {
			break
		}
	}
	if tbl == nil {
		return errors.New("beats: OrtApiBase.GetApi returned nil for supported API versions")
	}
	r.fn = bindORTFuncs(tbl)

	if err := r.fn.checkStatus(r.fn.createEnv(ortLogLevelError, "novel-beats", &r.env), "CreateEnv"); err != nil {
		return err
	}
	if err := r.fn.checkStatus(r.fn.createSessionOptions(&r.sessionOpts), "CreateSessionOptions"); err != nil {
		return err
	}
	_ = r.fn.checkStatus(r.fn.setIntraOpNumThreads(r.sessionOpts, ortIntraOpThreads), "SetIntraOpNumThreads")
	_ = r.fn.checkStatus(r.fn.setInterOpNumThreads(r.sessionOpts, ortInterOpThreads), "SetInterOpNumThreads")
	_ = r.fn.checkStatus(
		r.fn.setSessionGraphOptLevel(r.sessionOpts, ortGraphOptEnable),
		"SetSessionGraphOptimizationLevel",
	)
	if err := r.fn.checkStatus(
		r.fn.createCPUMemoryInfo(ortAllocatorArena, ortMemTypeDefault, &r.memInfo),
		"CreateCpuMemoryInfo",
	); err != nil {
		return err
	}

	dataPtr := unsafe.Pointer(&modelBytes[0])
	err = r.fn.checkStatus(
		r.fn.createSessionFromArray(r.env, dataPtr, uintptr(len(modelBytes)), r.sessionOpts, &r.session),
		"CreateSessionFromArray",
	)
	runtime.KeepAlive(modelBytes)
	if err != nil {
		return err
	}
	return r.inspectIO()
}

func (r *ortRunner) inspectIO() error {
	var alloc uintptr
	if err := r.fn.checkStatus(
		r.fn.getAllocatorWithDefaultOptions(&alloc),
		"GetAllocatorWithDefaultOptions",
	); err != nil {
		return err
	}

	var inCount uintptr
	if err := r.fn.checkStatus(r.fn.sessionGetInputCount(r.session, &inCount), "SessionGetInputCount"); err != nil {
		return err
	}
	r.inputNames = make([]string, 0, inCount)
	for i := range inCount {
		var cName *byte
		if err := r.fn.checkStatus(
			r.fn.sessionGetInputName(r.session, i, alloc, &cName),
			"SessionGetInputName",
		); err != nil {
			return err
		}
		name := cStringToGo(cName)
		_ = r.fn.checkStatus(r.fn.allocatorFree(alloc, unsafe.Pointer(cName)), "AllocatorFree")
		r.inputNames = append(r.inputNames, name)
	}

	var outCount uintptr
	if err := r.fn.checkStatus(r.fn.sessionGetOutputCount(r.session, &outCount), "SessionGetOutputCount"); err != nil {
		return err
	}
	if outCount == 0 {
		return errors.New("beats: onnx graph declares zero outputs")
	}
	var cOut *byte
	if err := r.fn.checkStatus(
		r.fn.sessionGetOutputName(r.session, 0, alloc, &cOut),
		"SessionGetOutputName",
	); err != nil {
		return err
	}
	r.outputName = cStringToGo(cOut)
	_ = r.fn.checkStatus(r.fn.allocatorFree(alloc, unsafe.Pointer(cOut)), "AllocatorFree")
	return nil
}

func cStringToGo(ptr *byte) string {
	if ptr == nil {
		return ""
	}
	buf := unsafe.Slice(ptr, ortMaxNameBytes)
	end := slices.Index(buf, 0)
	if end < 0 {
		end = len(buf)
	}
	return string(buf[:end])
}

func (r *ortRunner) InputNames() []string {
	return slices.Clone(r.inputNames)
}

func (r *ortRunner) Run(ctx context.Context, req ForwardRequest) (ForwardOutput, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return ForwardOutput{}, err
		}
	}
	if req.SeqLen <= 0 {
		return ForwardOutput{}, nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.session == 0 {
		return ForwardOutput{}, errors.New("beats: onnx session is closed")
	}

	names, buffers, err := selectORTInputs(r.inputNames, req)
	if err != nil {
		return ForwardOutput{}, err
	}

	shape := [ortTensorRankTwo]int64{1, int64(req.SeqLen)}
	inValues := make([]uintptr, len(buffers))
	inNameCStrs := make([][]byte, len(names))
	inNamePtrs := make([]uintptr, len(names))

	defer func() {
		for _, v := range inValues {
			if v != 0 {
				r.fn.releaseValue(v)
			}
		}
	}()

	for i, buf := range buffers {
		if len(buf) == 0 {
			return ForwardOutput{}, fmt.Errorf("beats: empty input tensor %q", names[i])
		}
		inNameCStrs[i] = append([]byte(names[i]), 0)
		inNamePtrs[i] = uintptr(unsafe.Pointer(&inNameCStrs[i][0]))
		bufPtr := unsafe.Pointer(&buf[0])
		shapePtr := unsafe.Pointer(&shape[0])
		if err := r.fn.checkStatus(
			r.fn.createTensorWithDataAsOrtValue(
				r.memInfo,
				bufPtr,
				uintptr(len(buf)*ortInt64ByteSize),
				shapePtr,
				uintptr(len(shape)),
				ortElemTypeInt64,
				&inValues[i],
			),
			"CreateTensorWithDataAsOrtValue",
		); err != nil {
			return ForwardOutput{}, err
		}
	}

	outNameCStr := append([]byte(r.outputName), 0)
	outNamePtr := uintptr(unsafe.Pointer(&outNameCStr[0]))
	var outVal uintptr

	runErr := r.fn.checkStatus(
		r.fn.run(
			r.session,
			0,
			unsafe.Pointer(&inNamePtrs[0]),
			unsafe.Pointer(&inValues[0]),
			uintptr(len(inValues)),
			unsafe.Pointer(&outNamePtr),
			1,
			unsafe.Pointer(&outVal),
		),
		"Run",
	)
	runtime.KeepAlive(inNameCStrs)
	runtime.KeepAlive(inNamePtrs)
	runtime.KeepAlive(buffers)
	runtime.KeepAlive(shape)
	runtime.KeepAlive(inValues)
	runtime.KeepAlive(outNameCStr)
	runtime.KeepAlive(outNamePtr)

	if runErr != nil {
		return ForwardOutput{}, runErr
	}
	if outVal == 0 {
		return ForwardOutput{}, errors.New("beats: onnxruntime Run returned nil output tensor")
	}
	defer r.fn.releaseValue(outVal)

	scores, err := r.extractOutputSalience(outVal, req.SeqLen)
	if err != nil {
		return ForwardOutput{}, err
	}
	return ForwardOutput{TokenScores: scores}, nil
}

func selectORTInputs(declared []string, req ForwardRequest) ([]string, [][]int64, error) {
	names := make([]string, 0, len(declared))
	buffers := make([][]int64, 0, len(declared))
	zeros := make([]int64, req.SeqLen)

	for _, name := range declared {
		switch name {
		case "input_ids":
			names = append(names, name)
			buffers = append(buffers, req.InputIDs)
		case "attention_mask":
			names = append(names, name)
			buffers = append(buffers, req.AttentionMask)
		case "token_type_ids":
			buf := req.TokenTypeIDs
			if len(buf) != req.SeqLen {
				buf = zeros
			}
			names = append(names, name)
			buffers = append(buffers, buf)
		case "pos_ids":
			buf := req.POSIDs
			if len(buf) != req.SeqLen {
				buf = zeros
			}
			names = append(names, name)
			buffers = append(buffers, buf)
		case "entity_ids":
			buf := req.EntityIDs
			if len(buf) != req.SeqLen {
				buf = zeros
			}
			names = append(names, name)
			buffers = append(buffers, buf)
		case "dep_ids":
			buf := req.DepIDs
			if len(buf) != req.SeqLen {
				buf = zeros
			}
			names = append(names, name)
			buffers = append(buffers, buf)
		default:
			return nil, nil, fmt.Errorf("beats: unsupported onnx graph input %q", name)
		}
	}
	if len(names) == 0 {
		return nil, nil, errors.New("beats: onnx graph has no recognized inputs")
	}
	return names, buffers, nil
}

func (r *ortRunner) extractOutputSalience(outVal uintptr, seqLen int) ([]float32, error) {
	var info uintptr
	if err := r.fn.checkStatus(
		r.fn.getTensorTypeAndShape(outVal, &info),
		"GetTensorTypeAndShape",
	); err != nil {
		return nil, err
	}
	defer r.fn.releaseTensorTypeAndShapeInfo(info)

	var elemType int32
	if err := r.fn.checkStatus(r.fn.getTensorElementType(info, &elemType), "GetTensorElementType"); err != nil {
		return nil, err
	}
	if elemType != ortElemTypeFloat {
		return nil, fmt.Errorf("beats: expected float32 output tensor, got ORT element type %d", elemType)
	}

	var dimCount uintptr
	if err := r.fn.checkStatus(r.fn.getDimensionsCount(info, &dimCount), "GetDimensionsCount"); err != nil {
		return nil, err
	}
	dims := make([]int64, dimCount)
	if dimCount > 0 {
		if err := r.fn.checkStatus(
			r.fn.getDimensions(info, unsafe.Pointer(&dims[0]), dimCount),
			"GetDimensions",
		); err != nil {
			return nil, err
		}
	}
	var elemCount uintptr
	if err := r.fn.checkStatus(
		r.fn.getTensorShapeElementCount(info, &elemCount),
		"GetTensorShapeElementCount",
	); err != nil {
		return nil, err
	}
	if elemCount == 0 {
		return nil, errors.New("beats: onnx output tensor is empty")
	}

	var dataPtr unsafe.Pointer
	if err := r.fn.checkStatus(r.fn.getTensorMutableData(outVal, &dataPtr), "GetTensorMutableData"); err != nil {
		return nil, err
	}
	if dataPtr == nil {
		return nil, errors.New("beats: GetTensorMutableData returned nil")
	}
	rawSlice := unsafe.Slice((*float32)(dataPtr), elemCount)
	rawCopy := slices.Clone(rawSlice)
	return logitsToTokenProbs(rawCopy, dims, seqLen), nil
}

func logitsToTokenProbs(raw []float32, dims []int64, seqLen int) []float32 {
	out := make([]float32, seqLen)
	if len(dims) >= ortTensorRankThree && dims[ortTensorRankTwo] == ortBinaryClassCount {
		for i := range seqLen {
			base := i * int(ortBinaryClassCount)
			if base+1 >= len(raw) {
				break
			}
			out[i] = binarySoftmaxPositive(raw[base], raw[base+1])
		}
		return out
	}
	for i := range seqLen {
		if i >= len(raw) {
			break
		}
		out[i] = sigmoidFloat32(raw[i])
	}
	return out
}

func sigmoidFloat32(x float32) float32 {
	return float32(1.0 / (1.0 + math.Exp(-float64(x))))
}

func binarySoftmaxPositive(negLogit, posLogit float32) float32 {
	m := max(float64(negLogit), float64(posLogit))
	eNeg := math.Exp(float64(negLogit) - m)
	ePos := math.Exp(float64(posLogit) - m)
	return float32(ePos / (eNeg + ePos))
}

func (r *ortRunner) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	if r.session != 0 {
		r.fn.releaseSession(r.session)
		r.session = 0
	}
	if r.memInfo != 0 {
		r.fn.releaseMemoryInfo(r.memInfo)
		r.memInfo = 0
	}
	if r.sessionOpts != 0 {
		r.fn.releaseSessionOptions(r.sessionOpts)
		r.sessionOpts = 0
	}
	if r.env != 0 {
		r.fn.releaseEnv(r.env)
		r.env = 0
	}
	if r.libHandle != 0 {
		err := closeSharedLib(r.libHandle)
		r.libHandle = 0
		return err
	}
	return nil
}
