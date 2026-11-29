//go:build windows

package harnesscli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const userEnvKey = `Environment`

func fileIdentity(name string, _ fs.FileInfo) (string, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return "", fmt.Errorf("encode installation path: %w", err)
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return "", fmt.Errorf("open installation identity: %w", err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return "", fmt.Errorf("read installation identity: %w", err)
	}
	return fmt.Sprintf("%d/%d/%d", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}

func openIdentityTarget(name string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, fmt.Errorf("encode installation target: %w", err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, fmt.Errorf("open installation target without following links: %w", err)
	}
	typ, err := windows.GetFileType(h)
	if err != nil || typ != windows.FILE_TYPE_DISK {
		_ = windows.CloseHandle(h)
		return nil, errors.New("installation target is not a disk file")
	}
	return os.NewFile(uintptr(h), name), nil
}

// readUserPath returns the entries of HKCU\Environment\Path (empty when unset).
func readUserPath() ([]string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, userEnvKey, registry.QUERY_VALUE)
	if err != nil {
		return nil, fmt.Errorf("open HKCU\\%s: %w", userEnvKey, err)
	}
	defer func() { _ = k.Close() }()
	val, _, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read user Path: %w", err)
	}
	return strings.Split(val, ";"), nil
}

// writeUserPath replaces HKCU\Environment\Path, keeping an expandable value
// expandable, then tells running programs the environment changed.
func writeUserPath(entries []string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, userEnvKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open HKCU\\%s: %w", userEnvKey, err)
	}
	defer func() { _ = k.Close() }()
	val := strings.Join(entries, ";")
	_, typ, err := k.GetStringValue("Path")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("read user Path: %w", err)
	}
	if err == nil && typ == registry.SZ {
		err = k.SetStringValue("Path", val)
	} else {
		err = k.SetExpandStringValue("Path", val)
	}
	if err != nil {
		return fmt.Errorf("write user Path: %w", err)
	}
	broadcastEnvChange()
	return nil
}

// broadcastEnvChange sends WM_SETTINGCHANGE so new processes see the change.
func broadcastEnvChange() {
	const (
		hwndBroadcast   = 0xffff
		wmSettingChange = 0x001a
		smtoAbortIfHung = 0x0002
	)
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")
	env, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	// The broadcast is best effort: a hung window or a failure only delays PATH pickup.
	_, _, callErr := proc.Call(hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(env)), smtoAbortIfHung, 5000, 0) //nolint:gosec // Win32 takes the UTF-16 pointer as uintptr; env outlives the call
	_ = callErr
}
