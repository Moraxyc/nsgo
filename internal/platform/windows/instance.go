//go:build windows

package windows

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

const (
	instanceMutexExists   = 183 // ERROR_ALREADY_EXISTS
	instancePipeConnected = 535 // ERROR_PIPE_CONNECTED
	instancePipeNoData    = 232 // ERROR_NO_DATA
	instanceInvalidHandle = ^uintptr(0)

	instanceGenericWrite        = 0x40000000
	instanceOpenExisting        = 3
	instancePipeAccessInbound   = 0x00000001
	instancePipeTypeMessage     = 0x00000004
	instancePipeReadmodeMessage = 0x00000002
	instancePipeWait            = 0x00000000
	instanceFirstPipeInstance   = 0x00080000

	instanceSecuritySQOSPresent = 0x00100000
	instanceSecurityAnonymous   = 0x00000000
	instanceSDDLRevision1       = 1
	instanceSEKernelObject      = 6
	instanceDACLSecurityInfo    = 0x00000004
)

var (
	createMutexW        = kernel32.NewProc("CreateMutexW")
	createNamedPipeW    = kernel32.NewProc("CreateNamedPipeW")
	connectNamedPipe    = kernel32.NewProc("ConnectNamedPipe")
	disconnectNamedPipe = kernel32.NewProc("DisconnectNamedPipe")
	createFileW         = kernel32.NewProc("CreateFileW")
	readFile            = kernel32.NewProc("ReadFile")
	writeFile           = kernel32.NewProc("WriteFile")
	closeHandle         = kernel32.NewProc("CloseHandle")
	sleep               = kernel32.NewProc("Sleep")
	processIDToSession  = kernel32.NewProc("ProcessIdToSessionId")

	getNamedPipeServerProcessID = kernel32.NewProc("GetNamedPipeServerProcessId")
	getNamedPipeServerSessionID = kernel32.NewProc("GetNamedPipeServerSessionId")
	convertStringSDToSDW        = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	convertSDToStringSDW        = advapi32.NewProc("ConvertSecurityDescriptorToStringSecurityDescriptorW")
	getSecurityInfo             = advapi32.NewProc("GetSecurityInfo")
	allowSetForegroundWindow    = user32.NewProc("AllowSetForegroundWindow")
)

// instance is a named mutex and its message pipe. The mutex prevents a second engine even while the first window is still being created; pending pipe messages wait until Run installs the delivery function.
type instance struct {
	mutex uintptr
	name  *uint16
	done  chan struct{}
	once  sync.Once

	mu      sync.Mutex
	deliver func(launch)
	pending []launch
}

// launch is what a launch hands the running app: the files and links it names and the label of the Jump List task it chose, if any.
type launch struct {
	engine.Launch
	Task string `json:"task,omitempty"`
}

func claimInstance(id, key string, args launch) (*instance, bool, error) {
	return claimInstanceWith(id, key, args, true)
}

// claimInstanceWith is claimInstance where handoff false, as in a dev build of an app with single_instance: strict, finds a running copy without sending it the launch.
func claimInstanceWith(id, key string, args launch, handoff bool) (*instance, bool, error) {
	mutexName, pipeName := instanceNames(id, key)
	h, _, err := createMutexW.Call(0, 1, uintptr(unsafe.Pointer(mutexName)))
	if h == 0 {
		return nil, false, fmt.Errorf("single-instance mutex: %w", err)
	}
	if err == syscall.Errno(instanceMutexExists) {
		closeHandle.Call(h)
		if !handoff {
			return nil, true, nil
		}
		if sendErr := sendInstance(pipeName, args); sendErr != nil {
			return nil, true, fmt.Errorf("could not hand launch to the running instance: %w", sendErr)
		}
		return nil, true, nil
	}
	pipe, pipeErr := createInstancePipe(pipeName)
	if pipe == instanceInvalidHandle {
		closeHandle.Call(h)
		return nil, false, fmt.Errorf("%w: %w", errInstancePipeUnavailable, pipeErr)
	}
	i := &instance{mutex: h, name: pipeName, done: make(chan struct{})}
	go i.serve(pipe)
	return i, false, nil
}

// instanceNames are the mutex and pipe of app id and key in this logon session. Local\ mutexes are per session already; pipe names are machine-wide, so the pipe's carries the session too, or a second user's launch would reach the first user's app.
func instanceNames(id, key string) (*uint16, *uint16) {
	identity := id
	if key != "" {
		identity += "\x00" + key
	}
	digest := driver.Sum256([]byte(identity))
	session, _ := currentSessionID()
	name := fmt.Sprintf("NSGo-%x", digest[:12])
	return wide("Local\\" + name), wide(fmt.Sprintf("\\\\.\\pipe\\%s-%d", name, session))
}

func currentSessionID() (uint32, error) {
	var session uint32
	ok, _, err := processIDToSession.Call(uintptr(syscall.Getpid()), uintptr(unsafe.Pointer(&session)))
	if ok == 0 {
		return 0, fmt.Errorf("query current session: %w", err)
	}
	return session, nil
}

func tokenUserSID(tok syscall.Token) (string, error) {
	user, err := tok.GetTokenUser()
	if err != nil {
		return "", err
	}
	if user == nil || user.User.Sid == nil {
		return "", errors.New("missing token user SID")
	}
	return user.User.Sid.String()
}

func currentUserSID() (string, error) {
	tok, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return "", err
	}
	defer tok.Close()
	return tokenUserSID(tok)
}

func processUserSID(pid uint32) (string, error) {
	if pid == 0 {
		return "", errors.New("invalid server process ID")
	}
	proc, _, err := openProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if proc == 0 {
		return "", fmt.Errorf("open server process %d: %w", pid, err)
	}
	defer closeHandle.Call(proc)
	var tok syscall.Token
	if err := syscall.OpenProcessToken(syscall.Handle(proc), syscall.TOKEN_QUERY, &tok); err != nil {
		return "", fmt.Errorf("open server process %d token: %w", pid, err)
	}
	defer tok.Close()
	return tokenUserSID(tok)
}

// verifyInstancePipeServer checks that the named pipe server runs in the
// sender's own logon session and as the sender's own user SID.
func verifyInstancePipeServer(h uintptr) (uint32, error) {
	selfSession, err := currentSessionID()
	if err != nil {
		return 0, err
	}
	selfSID, err := currentUserSID()
	if err != nil {
		return 0, fmt.Errorf("query sender user SID: %w", err)
	}
	var serverSession uint32
	if ok, _, err := getNamedPipeServerSessionID.Call(h, uintptr(unsafe.Pointer(&serverSession))); ok == 0 {
		return 0, fmt.Errorf("%w: query server session: %w", errInstancePeerUntrusted, err)
	}
	var serverPID uint32
	if ok, _, err := getNamedPipeServerProcessID.Call(h, uintptr(unsafe.Pointer(&serverPID))); ok == 0 {
		return 0, fmt.Errorf("%w: query server process: %w", errInstancePeerUntrusted, err)
	}
	serverSID, err := processUserSID(serverPID)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errInstancePeerUntrusted, err)
	}
	if err := verifyInstancePeerIdentity(
		instancePeerIdentity{session: selfSession, userSID: selfSID},
		instancePeerIdentity{session: serverSession, userSID: serverSID},
	); err != nil {
		return 0, err
	}
	return serverPID, nil
}

func sendInstance(name *uint16, args launch) error {
	return sendInstanceWith(name, args, verifyInstancePipeServer, func(pid uint32) {
		allowSetForegroundWindow.Call(uintptr(pid))
	})
}

func sendInstanceWith(name *uint16, args launch, verify func(uintptr) (uint32, error), allowForeground func(uint32)) error {
	payload, err := marshalInstanceLaunch(args.Launch, args.Task)
	if err != nil {
		return err
	}
	var lastErr error
	for range 20 {
		h, _, err := createFileW.Call(uintptr(unsafe.Pointer(name)), instanceGenericWrite, 0, 0,
			instanceOpenExisting, instanceSecuritySQOSPresent|instanceSecurityAnonymous, 0)
		if h != instanceInvalidHandle {
			sendErr := deliverInstanceLaunch(
				payload,
				func() (uint32, error) { return verify(h) },
				allowForeground,
				func(data []byte) error {
					var written uint32
					// WriteFile reports success by a nonzero result; LazyProc.Call's error is never nil.
					ok, _, writeErr := writeFile.Call(h, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&written)), 0)
					if ok == 0 {
						return fmt.Errorf("write instance pipe: %w", writeErr)
					}
					if written != uint32(len(data)) {
						return fmt.Errorf("short write to instance pipe (%d of %d bytes)", written, len(data))
					}
					return nil
				},
			)
			closeHandle.Call(h)
			return sendErr
		}
		lastErr = err
		// The first process may still be servicing a prior launch. Retry briefly; a
		// mutex owner is authoritative even if it never reaches its loop.
		sleep.Call(50)
	}
	return fmt.Errorf("connect instance pipe: %w", lastErr)
}

func (i *instance) serve(pipe uintptr) {
	defer closeHandle.Call(pipe)
	for {
		args, received := receiveInstance(pipe)
		select {
		case <-i.done:
			return
		default:
		}
		if received {
			i.enqueue(args)
		}
	}
}

// createInstancePipe creates the one inbound instance of the pipe name with a
// protected DACL granting access only to the current user's SID;
// FILE_FLAG_FIRST_PIPE_INSTANCE makes sure only the mutex's owner may serve
// this name.
func createInstancePipe(name *uint16) (uintptr, error) {
	sid, err := currentUserSID()
	if err != nil {
		return instanceInvalidHandle, fmt.Errorf("resolve current user SID: %w", err)
	}
	sddl, err := instancePipeSDDL(sid)
	if err != nil {
		return instanceInvalidHandle, err
	}
	var sd uintptr
	ok, _, sdErr := convertStringSDToSDW.Call(
		uintptr(unsafe.Pointer(wide(sddl))),
		instanceSDDLRevision1,
		uintptr(unsafe.Pointer(&sd)),
		0,
	)
	if ok == 0 || sd == 0 {
		return instanceInvalidHandle, fmt.Errorf("build pipe security descriptor: %w", sdErr)
	}
	defer syscall.LocalFree(syscall.Handle(sd))

	sa := syscall.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(syscall.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
	pipe, _, err := createNamedPipeW.Call(uintptr(unsafe.Pointer(name)),
		instancePipeAccessInbound|instanceFirstPipeInstance, instancePipeTypeMessage|instancePipeReadmodeMessage|instancePipeWait,
		1, 64<<10, 64<<10, 0, uintptr(unsafe.Pointer(&sa)))
	return pipe, err
}

// readPipeDACLSDDL reads the explicit DACL of pipe as an SDDL string.
func readPipeDACLSDDL(pipe uintptr) (string, error) {
	var dacl, sd uintptr
	r, _, _ := getSecurityInfo.Call(
		pipe,
		instanceSEKernelObject,
		instanceDACLSecurityInfo,
		0, 0,
		uintptr(unsafe.Pointer(&dacl)),
		0,
		uintptr(unsafe.Pointer(&sd)),
	)
	if r != 0 {
		return "", fmt.Errorf("GetSecurityInfo: %w", syscall.Errno(r))
	}
	if sd != 0 {
		defer syscall.LocalFree(syscall.Handle(sd))
	}
	var strPtr *uint16
	var strLen uint32
	ok, _, err := convertSDToStringSDW.Call(
		sd,
		instanceSDDLRevision1,
		instanceDACLSecurityInfo,
		uintptr(unsafe.Pointer(&strPtr)),
		uintptr(unsafe.Pointer(&strLen)),
	)
	if ok == 0 || strPtr == nil {
		return "", fmt.Errorf("ConvertSecurityDescriptorToStringSecurityDescriptorW: %w", err)
	}
	defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(strPtr)))
	return syscall.UTF16ToString(unsafe.Slice(strPtr, strLen)), nil
}

// receiveInstance waits for one launch to connect to pipe and reads the message it wrote. A sender connects, writes and closes in one go, so it may be done before ConnectNamedPipe is called: ConnectNamedPipe then fails with ERROR_PIPE_CONNECTED if the sender is still connected, or ERROR_NO_DATA if it has already closed its end, and in both cases its message is waiting in the pipe's buffer to be read (CPython's multiprocessing handles the second case the same way, bpo-14725).
func receiveInstance(pipe uintptr) (launch, bool) {
	var args launch
	connected, _, err := connectNamedPipe.Call(pipe, 0)
	if connected == 0 && err != syscall.Errno(instancePipeConnected) && err != syscall.Errno(instancePipeNoData) {
		return args, false
	}
	defer disconnectNamedPipe.Call(pipe)
	data, err := readInstanceMessage(engine.MaxLaunchPayload, instanceReadChunk, func(dst []byte) (int, bool, error) {
		var read uint32
		ok, _, callErr := readFile.Call(pipe, uintptr(unsafe.Pointer(&dst[0])), uintptr(len(dst)), uintptr(unsafe.Pointer(&read)), 0)
		if ok == 0 {
			if callErr == syscall.Errno(instancePipeMoreData) {
				return int(read), true, nil
			}
			return 0, false, callErr
		}
		return int(read), false, nil
	})
	if err != nil {
		if errors.Is(err, errInstancePayloadTooLarge) {
			logging.Warnf("nsgo: ignoring launch handoff: %v", err)
		}
		return args, false
	}
	l, task, err := engine.UnmarshalLaunchJSON(data)
	if err != nil {
		return args, false
	}
	return launch{Launch: l, Task: task}, true
}

func (i *instance) enqueue(args launch) {
	if args.Task == "" && args.LoginOnly() {
		return
	}
	i.mu.Lock()
	if i.deliver == nil {
		i.pending = append(i.pending, args)
		i.mu.Unlock()
		return
	}
	deliver := i.deliver
	i.mu.Unlock()
	deliver(args)
}

func (i *instance) setDelivery(deliver func(launch)) {
	i.mu.Lock()
	i.deliver = deliver
	pending := i.pending
	i.pending = nil
	i.mu.Unlock()
	for _, args := range pending {
		deliver(args)
	}
}

// close gives up the mutex and ends serve: it connects to the pipe once, so the ConnectNamedPipe serve waits in returns and serve closes its own handle.
func (i *instance) close() {
	if i == nil {
		return
	}
	i.once.Do(func() {
		close(i.done)
		if h, _, _ := createFileW.Call(uintptr(unsafe.Pointer(i.name)), instanceGenericWrite, 0, 0,
			instanceOpenExisting, instanceSecuritySQOSPresent|instanceSecurityAnonymous, 0); h != instanceInvalidHandle {
			closeHandle.Call(h)
		}
		closeHandle.Call(i.mutex)
	})
}
