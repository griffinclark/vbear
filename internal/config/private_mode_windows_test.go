//go:build windows

package config

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPrivateWindowsDirectoryAndInheritedFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "private")
	if err := EnsurePrivateDir(root); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(root, "backup.md")
	if err := os.WriteFile(backup, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := CheckPrivatePath(backup, false); err != nil {
		t.Fatal(err)
	}
	// Grant read access on an empty fixture directory and verify the
	// existing-directory path refuses to place personal backups there.
	existing := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(existing, 0700); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FR;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(existing, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivateDir(existing); err == nil {
		t.Fatal("accepted a directory readable by Everyone")
	}
}
