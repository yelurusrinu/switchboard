package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// shellArgs is how the shell is started: a login shell on Unix, a plain
// interactive PowerShell on Windows (which has no such thing as a login shell).
func shellArgs() []string {
	if runtime.GOOS == "windows" {
		return []string{"-NoLogo"}
	}
	return []string{"-l"}
}

// windowsShell prefers PowerShell 7, then Windows PowerShell, then cmd.
func windowsShell() string {
	for _, name := range []string{"pwsh.exe", "powershell.exe"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	if c := os.Getenv("ComSpec"); c != "" {
		return c
	}
	return "cmd.exe"
}

// windowsEnvironment is the Windows shell's environment: not inherited whole,
// so a token in the Manager's own environment never reaches the shell, but
// keeping the variables Windows programs cannot start without.
func windowsEnvironment(workspace, sh string) []string {
	env := []string{
		"HOME=" + workspace,
		"HOMEDRIVE=" + filepath.VolumeName(workspace),
		"PWD=" + workspace,
		"SHELL=" + sh,
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"JCM_TERMINAL=1",
	}
	for _, k := range []string{"SystemRoot", "SystemDrive", "windir", "ComSpec", "PATH", "PATHEXT", "TEMP", "TMP",
		"USERNAME", "USERDOMAIN", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "PROGRAMDATA", "ProgramFiles",
		"ProgramFiles(x86)", "ProgramW6432", "COMPUTERNAME", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "OS"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}
