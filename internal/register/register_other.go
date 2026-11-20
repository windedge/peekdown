//go:build !windows

package register

import "errors"

// Register is unavailable outside Windows: file association
// registration is only supported on Windows.
func Register() (string, error) {
	return "", errors.New("file association registration is only supported on Windows")
}
