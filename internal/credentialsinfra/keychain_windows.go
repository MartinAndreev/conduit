//go:build windows

package credentialsinfra

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"syscall"

	"github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/credentials/rules"
)

const defaultKeychainService = "io.conduit.credentials"

type storedPayload struct {
	Account string `json:"account,omitempty"`
	Secret  string `json:"secret"`
}

// OSKeychainStore stores credentials in Windows Credential Manager via
// CredWriteW / CredReadW / CredDeleteW (invoked through PowerShell P/Invoke)
// so secrets never touch plaintext files on disk.
type OSKeychainStore struct {
	Service string
}

// NewOSKeychainStore returns the native Windows Credential Manager store.
func NewOSKeychainStore() *OSKeychainStore {
	return &OSKeychainStore{Service: defaultKeychainService}
}

func (s *OSKeychainStore) targetName(provider string) string {
	svc := strings.TrimSpace(s.Service)
	if svc == "" {
		svc = defaultKeychainService
	}
	return svc + ":" + provider
}

func (s *OSKeychainStore) BackendName() string {
	return "Windows Credential Manager"
}

const winCredHelperPS = `
Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
using System.Text;

public static class ConduitCred {
  [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
  public struct CREDENTIAL {
    public uint Flags;
    public uint Type;
    public string TargetName;
    public string Comment;
    public System.Runtime.InteropServices.ComTypes.FILETIME LastWritten;
    public uint CredentialBlobSize;
    public IntPtr CredentialBlob;
    public uint Persist;
    public uint AttributeCount;
    public IntPtr Attributes;
    public string TargetAlias;
    public string UserName;
  }
  [DllImport("advapi32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
  public static extern bool CredWrite(ref CREDENTIAL userCredential, uint flags);
  [DllImport("advapi32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
  public static extern bool CredRead(string target, uint type, uint reservedFlag, out IntPtr credentialPtr);
  [DllImport("advapi32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
  public static extern bool CredDelete(string target, uint type, uint flags);
  [DllImport("advapi32.dll", SetLastError = true)]
  public static extern void CredFree(IntPtr buffer);

  public static void Write(string target, string user, string secret) {
    byte[] bytes = Encoding.UTF8.GetBytes(secret);
    CREDENTIAL c = new CREDENTIAL();
    c.Type = 1; // CRED_TYPE_GENERIC
    c.TargetName = target;
    c.UserName = user;
    c.Persist = 2; // CRED_PERSIST_LOCAL_MACHINE
    c.CredentialBlobSize = (uint)bytes.Length;
    c.CredentialBlob = Marshal.AllocCoTaskMem(bytes.Length);
    try {
      Marshal.Copy(bytes, 0, c.CredentialBlob, bytes.Length);
      if (!CredWrite(ref c, 0)) throw new Exception("CredWrite failed: " + Marshal.GetLastWin32Error());
    } finally {
      Marshal.FreeCoTaskMem(c.CredentialBlob);
    }
  }
  public static string Read(string target) {
    IntPtr ptr;
    if (!CredRead(target, 1, 0, out ptr)) {
      int code = Marshal.GetLastWin32Error();
      if (code == 1168) return null; // ERROR_NOT_FOUND
      throw new Exception("CredRead failed with Win32 error " + code);
    }
    try {
      CREDENTIAL c = (CREDENTIAL)Marshal.PtrToStructure(ptr, typeof(CREDENTIAL));
      byte[] bytes = new byte[c.CredentialBlobSize];
      if (c.CredentialBlobSize > 0) Marshal.Copy(c.CredentialBlob, bytes, 0, (int)c.CredentialBlobSize);
      return Encoding.UTF8.GetString(bytes);
    } finally {
      CredFree(ptr);
    }
  }
  public static bool Delete(string target) {
    if (!CredDelete(target, 1, 0)) {
      int code = Marshal.GetLastWin32Error();
      if (code == 1168) return false; // ERROR_NOT_FOUND
      throw new Exception("CredDelete failed with Win32 error " + code);
    }
    return true;
  }
}
"@
`

func (s *OSKeychainStore) Get(ctx context.Context, provider string) (string, string, error) {
	id, err := rules.NormalizeProviderID(provider)
	if err != nil {
		return "", "", err
	}
	script := winCredHelperPS + fmt.Sprintf("\n$v = [ConduitCred]::Read('%s')\nif ($null -eq $v) { exit 44 }\nWrite-Output $v\n", s.targetName(id))
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 44 {
			return "", "", credentials.ErrNotFound
		}
		return "", "", fmt.Errorf("read windows credential for %s: %w", id, rules.SanitizeError(err))
	}
	raw := strings.TrimSpace(stdout.String())
	if raw == "" {
		return "", "", credentials.ErrNotFound
	}
	var payload storedPayload
	if strings.HasPrefix(raw, "{") && json.Unmarshal([]byte(raw), &payload) == nil && payload.Secret != "" {
		return payload.Account, payload.Secret, nil
	}
	return "", raw, nil
}

func (s *OSKeychainStore) Set(ctx context.Context, provider string, account string, secret string) error {
	id, err := rules.NormalizeProviderID(provider)
	if err != nil {
		return err
	}
	if err := rules.ValidateSecret(secret); err != nil {
		return err
	}
	payloadBytes, err := json.Marshal(storedPayload{
		Account: strings.TrimSpace(account),
		Secret:  strings.TrimSpace(secret),
	})
	if err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString(payloadBytes)
	script := winCredHelperPS + fmt.Sprintf(
		"\n$b = [Console]::In.ReadToEnd().Trim()\n$raw = [System.Text.Encoding]::UTF8.GetString([System.Convert]::FromBase64String($b))\n[ConduitCred]::Write('%s', '%s', $raw)\n",
		s.targetName(id),
		id,
	)
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stdin = strings.NewReader(encoded)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("write windows credential for %s: %w", id, rules.SanitizeError(err, secret))
	}
	return nil
}

func (s *OSKeychainStore) Delete(ctx context.Context, provider string) error {
	id, err := rules.NormalizeProviderID(provider)
	if err != nil {
		return err
	}
	script := winCredHelperPS + fmt.Sprintf("\nif (-not [ConduitCred]::Delete('%s')) { exit 44 }\n", s.targetName(id))
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 44 {
			return credentials.ErrNotFound
		}
		return fmt.Errorf("delete windows credential for %s: %w", id, rules.SanitizeError(err))
	}
	return nil
}
