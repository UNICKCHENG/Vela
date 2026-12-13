package syncer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func privateDir(name string, info os.FileInfo) bool {
	if !safeEntry(name) {
		return false
	}
	user, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return false
	}
	sd, e := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if e != nil {
		return false
	}
	acl, _, e := sd.DACL()
	return e == nil && windows.SetNamedSecurityInfo(name, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil) == nil
}

func lockState(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, new(windows.Overlapped))
}

func attrs(name string) (windows.ByHandleFileInformation, error) {
	var info windows.ByHandleFileInformation
	p, e := windows.UTF16PtrFromString(name)
	if e != nil {
		return info, e
	}
	h, e := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return info, e
	}
	defer windows.CloseHandle(h)
	if e = windows.GetFileInformationByHandle(h, &info); e != nil {
		return info, e
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return info, windows.ERROR_ACCESS_DENIED
	}
	return info, nil
}

func safeEntry(name string) bool {
	p, e := windows.UTF16PtrFromString(name)
	if e != nil {
		return false
	}
	a, e := windows.GetFileAttributes(p)
	return e == nil && a&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0
}

func identity(root string, _ os.FileInfo) (string, error) {
	for p := root; ; p = filepath.Dir(p) {
		if !safeEntry(p) {
			return "", windows.ERROR_ACCESS_DENIED
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	st, e := attrs(root)
	if e != nil {
		return "", e
	}
	return digest([]any{st.VolumeSerialNumber, st.FileIndexHigh, st.FileIndexLow}), nil
}

func fileStamp(name string) (string, error) {
	st, e := attrs(name)
	if e != nil {
		return "", e
	}
	return fmt.Sprintf("%d-%d-%d-%d", st.VolumeSerialNumber, st.FileIndexHigh, st.FileIndexLow, st.LastWriteTime.Nanoseconds()), nil
}

func allowedComponent(s string) bool {
	return filepath.IsLocal(s) && !strings.ContainsAny(s, "<>\"|?*") && !strings.HasSuffix(s, ".")
}
