package workspaces

import (
	"fmt"
	"os"
	"reflect"
)

// Identity detects replacement at a shared path without reading file contents.
// Team mode targets local Linux filesystems. Unsupported filesystems fail closed
// rather than letting a pathname silently grant access to a replacement file.
func Identity(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	value := reflect.ValueOf(info.Sys())
	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return "", fmt.Errorf("filesystem identity unavailable")
	}
	dev, ino := value.FieldByName("Dev"), value.FieldByName("Ino")
	if !dev.IsValid() || !ino.IsValid() || !dev.CanInterface() || !ino.CanInterface() {
		return "", fmt.Errorf("filesystem identity unavailable")
	}
	return fmt.Sprintf("%v:%v", dev.Interface(), ino.Interface()), nil
}
