package sandbox

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ShellExecuteEx("runas") does not forward stderr. Send one bounded message
// on a local, single-use pipe. Only the process exit code determines success.
const grantPipePrefix = `\\.\pipe\theora-grant-`
const grantReportSize = 32 * 1024

func validReportKey(key string) bool {
	_, err := hex.DecodeString(key)
	return len(key) == 32 && err == nil
}

func grantReportPipe() (windows.Handle, string, error) {
	var nonce [16]byte
	rand.Read(nonce[:])
	key := hex.EncodeToString(nonce[:])
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;OW)(A;;GW;;;BA)")
	if err != nil {
		return 0, "", err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	h, err := windows.CreateNamedPipe(windows.StringToUTF16Ptr(grantPipePrefix+key),
		windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_REJECT_REMOTE_CLIENTS|windows.PIPE_TYPE_MESSAGE|windows.PIPE_NOWAIT, 1, 0, grantReportSize, 0, &sa)
	return h, key, err
}

func sendGrantReport(key, message string) error {
	// Never let a pipe server impersonate the elevated caller.
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(grantPipePrefix+key), windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.SECURITY_SQOS_PRESENT|windows.SECURITY_ANONYMOUS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	mode := uint32(windows.PIPE_NOWAIT)
	if err = windows.SetNamedPipeHandleState(h, &mode, nil, nil); err != nil {
		return err
	}
	if len(message) > grantReportSize {
		message = strings.ToValidUTF8(message[:grantReportSize-3], "") + "..."
	}
	var sent uint32
	if err = windows.WriteFile(h, []byte(message), &sent, nil); err != nil {
		return err
	}
	if int(sent) != len(message) {
		return windows.ERROR_WRITE_FAULT
	}
	return nil
}

// The helper has exited. Never wait for a connection or accept another
// process's diagnostic, even if it learned the pipe name.
func readGrantReport(h, process windows.Handle, path string) error {
	var client uint32
	pid, err := windows.GetProcessId(process)
	if err == nil && windows.GetNamedPipeClientProcessId(h, &client) == nil && client == pid {
		buf := make([]byte, grantReportSize)
		var n uint32
		if windows.ReadFile(h, buf, &n, nil) == nil && n > 0 {
			return errors.New(string(buf[:n]))
		}
	}
	return fmt.Errorf("%s 하위 일부의 권한 변경 실패 · 상세 결과를 받지 못했습니다. 다음 샌드박스 실행 때 남은 권한 문제를 다시 확인합니다.", path)
}
