//go:build !darwin

package library

import "os"

func noCache(*os.File) {}
