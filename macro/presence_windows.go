package main

import (
	"errors"
	"io"
	"os"
)

// dialDiscord находит канал Discord. Номер не всегда нулевой: у обычного Discord и у пробных версий каналы разные.
func dialDiscord() (io.ReadWriteCloser, error) {
	for i := range 10 {
		if f, err := os.OpenFile(`\\.\pipe\discord-ipc-`+itoa(i), os.O_RDWR, 0); err == nil {
			return f, nil
		}
	}
	return nil, errors.New("Discord не открыт")
}
