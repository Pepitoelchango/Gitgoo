//go:build windows

package winidentity

import (
	"syscall"
)

// identity is a legacy Windows volume serial and file index pair. It is not
// a persistent, globally unique ID: ReFS, remote volumes, ID reuse, cloning
// and mount changes require further adjudication before operational use.
type identity struct {
	volume uint32
	index  uint64
}

// inspectDirectory opens each component without following its final reparse
// point and retains all handles until the observation completes. Not sharing
// delete reduces rename races on ordinary Windows filesystems. This is a
// fixture-only observation, not a hostile-writer containment guarantee.
func inspectDirectory(path string) (identity, error) {
	root, parts, err := parsePath(path)
	if err != nil {
		return identity{}, err
	}
	handles := make([]syscall.Handle, 0, len(parts)+1)
	defer func() {
		for i := len(handles) - 1; i >= 0; i-- {
			_ = syscall.CloseHandle(handles[i])
		}
	}()
	current := root
	var result identity
	for i := 0; i <= len(parts); i++ {
		if i > 0 {
			if i > 1 {
				current += "\\"
			}
			current += parts[i-1]
		}
		name, e := syscall.UTF16PtrFromString(current)
		if e != nil {
			return identity{}, ErrPath
		}
		// FILE_READ_ATTRIBUTES = 0x80. No write or DELETE access requested.
		h, e := syscall.CreateFile(name, 0x80, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if e != nil {
			return identity{}, ErrIdentity
		}
		handles = append(handles, h)
		var info syscall.ByHandleFileInformation
		if syscall.GetFileInformationByHandle(h, &info) != nil || info.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 || info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return identity{}, ErrIdentity
		}
		result = identity{volume: info.VolumeSerialNumber, index: uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)}
		if result.index == 0 {
			return identity{}, ErrIdentity
		}
	}
	return result, nil
}
