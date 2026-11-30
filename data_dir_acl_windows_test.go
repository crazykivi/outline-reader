//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

func TestValidateDataDirACLAllowsPrivateTempDir(t *testing.T) {
	require.NoError(t, validateDataDirACL(t.TempDir()))
}

func TestValidateDataDirACLRejectsEveryone(t *testing.T) {
	dir := t.TempDir()
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;WD)")
	require.NoError(t, err)
	dacl, _, err := sd.DACL()
	require.NoError(t, err)
	err = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil)
	require.NoError(t, err)

	require.Error(t, validateDataDirACL(dir))
}

func TestValidateNoReparsePointsRejectsParentSymlink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	require.NoError(t, os.Mkdir(target, 0o700))

	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("directory symlinks are unavailable: %v", err)
	}

	nested := filepath.Join(link, "nested")
	require.NoError(t, os.Mkdir(nested, 0o700))
	require.Error(t, validateNoReparsePoints(nested))
	require.Error(t, validateDataDirACL(nested))
}

func TestPortableDataDirRejectsUnsafePermissions(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "data")
	require.NoError(t, os.Mkdir(dir, 0o700))

	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;WD)")
	require.NoError(t, err)
	dacl, _, err := sd.DACL()
	require.NoError(t, err)
	err = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil)
	require.NoError(t, err)

	_, err = portableDataDir(base)
	require.Error(t, err)
}

func TestValidateDataDirACLRejectsInheritOnlyUserAccess(t *testing.T) {
	dir := t.TempDir()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	require.NoError(t, err)

	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICIIO;FA;;;" + user.User.Sid.String() + ")")
	require.NoError(t, err)
	dacl, _, err := sd.DACL()
	require.NoError(t, err)
	err = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil)
	require.NoError(t, err)

	require.Error(t, validateDataDirACL(dir))
}

func TestValidateDataDirACLRejectsReadOnlyUserAccess(t *testing.T) {
	dir := t.TempDir()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	require.NoError(t, err)

	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FR;;;" + user.User.Sid.String() + ")")
	require.NoError(t, err)
	dacl, _, err := sd.DACL()
	require.NoError(t, err)
	err = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil)
	require.NoError(t, err)

	require.Error(t, validateDataDirACL(dir))
}
