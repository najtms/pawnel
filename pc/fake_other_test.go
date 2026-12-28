//go:build !windows

package main

import (
	"io"
	"net"
	"os"
	"testing"
)

func fakePipe(t *testing.T) func() io.ReadWriteCloser {
	p := t.TempDir() + "/d"
	os.Setenv("PCPANEL_DISCORD", p)
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	return func() io.ReadWriteCloser { c, _ := l.Accept(); return c }
}
