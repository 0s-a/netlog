package main

import (
	"context"
	"errors"

	"golang.org/x/sys/unix"
)

func enableRawMode(fd int) (func(), error) {
	orig, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, err
	}
	raw := *orig
	raw.Lflag &^= unix.ECHO | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Iflag &^= unix.IXON | unix.ICRNL
	raw.Cc[unix.VMIN] = 1
	raw.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return nil, err
	}
	return func() {
		_ = unix.IoctlSetTermios(fd, unix.TCSETS, orig)
	}, nil
}

func readKeysLoopFD(ctx context.Context, fd int, onKey func(byte)) {
	var buf [1]byte
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		if ctx.Err() != nil {
			return
		}
		n, err := unix.Poll(fds, 100)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return
		}
		if n == 0 {
			continue
		}
		if fds[0].Revents&(unix.POLLERR|unix.POLLNVAL) != 0 {
			return
		}
		if fds[0].Revents&unix.POLLIN != 0 {
			nr, rerr := unix.Read(fd, buf[:])
			if nr > 0 {
				if buf[0] == 0x1b && consumeEscapeSequence(fd) {
					continue
				}
				onKey(buf[0])
				continue
			}
			if rerr != nil && (errors.Is(rerr, unix.EINTR) || errors.Is(rerr, unix.EAGAIN)) {
				continue
			}
			return
		}
		if fds[0].Revents&unix.POLLHUP != 0 {
			return
		}
	}
}

// consumeEscapeSequence checks if an ESC (0x1b) byte is the prefix of a multi-byte
// terminal escape sequence (e.g. arrow keys \x1b[A). If so, it drains the sequence
// and returns true; otherwise returns false so standalone Esc still acts as quit.
func consumeEscapeSequence(fd int) bool {
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, 20)
	if err != nil || n == 0 || fds[0].Revents&unix.POLLIN == 0 {
		return false
	}
	var seq [16]byte
	_, _ = unix.Read(fd, seq[:])
	return true
}
