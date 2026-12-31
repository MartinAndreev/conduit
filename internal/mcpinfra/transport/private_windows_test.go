//go:build windows

package transport

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func requireOnlyThisUser(t *testing.T, path string) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("read the access list of %s: %v", path, err)
	}
	user, err := currentUserSID()
	if err != nil {
		t.Fatal(err)
	}
	list := sd.String()
	for _, entry := range strings.Split(list, "(")[1:] {
		if !strings.HasSuffix(entry, ";SY)") && !strings.HasSuffix(entry, ";"+user.String()+")") && !strings.HasSuffix(entry, ";LA)") {
			t.Fatalf("%s is open to somebody else: %s", path, list)
		}
	}
	if !strings.Contains(list, "(") {
		t.Fatalf("%s has no access list: %s", path, list)
	}
}
