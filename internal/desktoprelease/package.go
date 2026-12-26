// Package desktoprelease defines the signed desktop installer targets.
package desktoprelease

import (
	"debug/pe"
	"io"
)

// Version identifies the client, installer and signed feed independently of
// the server version reported by /api/info.
const Version = "1.4.1"

const MaxSize = 512 << 20

// Installer is the fixed update path component, never a user-supplied filename.
func Installer(target string) string {
	switch target {
	case "windows/amd64":
		return "Zhiheng-Setup.exe"
	case "darwin/amd64", "darwin/arm64":
		return "Zhiheng.dmg"
	}
	return ""
}

// Check the container in addition to the signed target and SHA-256. NSIS
// loaders may themselves be 32-bit even when their payload is x64.
func Valid(target string, file io.ReaderAt, size int64) bool {
	if size < 512 || size > MaxSize {
		return false
	}
	switch target {
	case "darwin/amd64", "darwin/arm64":
		var tag [4]byte
		_, err := file.ReadAt(tag[:], size-512)
		return err == nil && string(tag[:]) == "koly"
	case "windows/amd64":
		exe, err := pe.NewFile(file)
		if err != nil {
			return false
		}
		defer exe.Close()
		return (exe.Machine == pe.IMAGE_FILE_MACHINE_I386 || exe.Machine == pe.IMAGE_FILE_MACHINE_AMD64) &&
			exe.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE != 0 && exe.Characteristics&pe.IMAGE_FILE_DLL == 0
	}
	return false
}
