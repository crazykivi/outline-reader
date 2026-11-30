//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const inheritOnlyACE = 0x08
const directoryWriteAccess = 0x00000002 | 0x00000004

func validateNoReparsePoints(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve directory path: %w", err)
	}

	volume := filepath.VolumeName(abs)
	if volume == "" {
		return fmt.Errorf("directory path has no volume")
	}

	current := volume + string(os.PathSeparator)
	relative := strings.TrimLeft(strings.TrimPrefix(abs, volume), `/\`)
	for _, part := range strings.FieldsFunc(relative, func(r rune) bool {
		return r == '/' || r == '\\'
	}) {
		current = filepath.Join(current, part)
		pathPtr, err := windows.UTF16PtrFromString(current)
		if err != nil {
			return fmt.Errorf("encode directory path: %w", err)
		}
		handle, err := windows.CreateFile(
			pathPtr,
			windows.FILE_READ_ATTRIBUTES,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil,
			windows.OPEN_EXISTING,
			windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
			0,
		)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("open directory path component %q: %w", current, err)
		}

		var info windows.ByHandleFileInformation
		infoErr := windows.GetFileInformationByHandle(handle, &info)
		closeErr := windows.CloseHandle(handle)
		if infoErr != nil {
			return fmt.Errorf("read directory path component %q: %w", current, infoErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close directory path component %q: %w", current, closeErr)
		}
		if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("directory path contains a reparse point: %s", current)
		}
		if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			return fmt.Errorf("directory path component is not a directory: %s", current)
		}
	}

	return nil
}

func validateDataDirACL(path string) error {
	if err := validateNoReparsePoints(path); err != nil {
		return err
	}

	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fmt.Errorf("encode directory path: %w", err)
	}
	attrs, err := windows.GetFileAttributes(pathPtr)
	if err != nil {
		return fmt.Errorf("read directory attributes: %w", err)
	}
	if attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return fmt.Errorf("path is not a directory")
	}

	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read security descriptor: %w", err)
	}

	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return fmt.Errorf("read current user SID: %w", err)
	}
	systemSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return fmt.Errorf("resolve SYSTEM SID: %w", err)
	}
	adminSID, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return fmt.Errorf("resolve Administrators SID: %w", err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return fmt.Errorf("read directory owner: %w", err)
	}
	if owner == nil || (!owner.Equals(user.User.Sid) && !owner.Equals(systemSID) && !owner.Equals(adminSID)) {
		return fmt.Errorf("directory is not owned by a trusted account")
	}

	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		if err != nil {
			return fmt.Errorf("read directory DACL: %w", err)
		}
		return fmt.Errorf("directory has a null DACL")
	}

	creatorSID, err := windows.CreateWellKnownSid(windows.WinCreatorOwnerSid)
	if err != nil {
		return fmt.Errorf("resolve CREATOR OWNER SID: %w", err)
	}

	var userAccess windows.ACCESS_MASK
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return fmt.Errorf("read directory ACL entry: %w", err)
		}
		if ace == nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return fmt.Errorf("directory ACL contains an unsupported access entry")
		}

		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		switch {
		case sid.Equals(user.User.Sid):
			if ace.Header.AceFlags&inheritOnlyACE == 0 {
				if ace.Mask&windows.GENERIC_ALL != 0 {
					userAccess |= directoryWriteAccess
				} else {
					userAccess |= ace.Mask
				}
			}
		case sid.Equals(systemSID), sid.Equals(adminSID):
		case sid.Equals(creatorSID) && ace.Header.AceFlags&inheritOnlyACE != 0:
		default:
			return fmt.Errorf("directory ACL grants access to an unexpected account")
		}
	}
	if userAccess&directoryWriteAccess != directoryWriteAccess {
		return fmt.Errorf("directory ACL does not grant the current user write access")
	}
	return nil
}
