package kopia

import (
	"fmt"
	"os"
)

// ErrTargetNotEmpty means a restore would write into a folder that already has files.
var ErrTargetNotEmpty = fmt.Errorf("restore target is not empty")

// TargetIsRestorable allows a missing path or an empty directory and refuses anything else.
func TargetIsRestorable(path string) error {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrTargetNotEmpty, path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("%w: %s", ErrTargetNotEmpty, path)
	}
	return nil
}
