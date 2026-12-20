//go:build !windows

package main

import (
	"encoding/base64"
	"strings"
)

// Development builds on other systems only encode the password; the Windows build
// encrypts it with the Data Protection API.
func protect(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	return "b64:" + base64.StdEncoding.EncodeToString([]byte(s)), nil
}

func unprotect(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, "b64:"))
	return string(b), err
}
