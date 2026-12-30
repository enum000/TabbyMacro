//go:build !windows

package main

import (
	"errors"
	"io"
)

func dialDiscord() (io.ReadWriteCloser, error) { return nil, errors.New("только для Windows") }
