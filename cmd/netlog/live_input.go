package main

import (
	"context"
	"errors"

	"golang.org/x/sys/unix"
)

const (
	keyUp   byte = 0x80
	keyDown byte = 0x81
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
				if buf[0] == 0x1b {
					if key, isSeq := consumeEscapeSequence(fd); isSeq {
						if key != 0 {
							onKey(key)
						}
						continue
					}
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

// consumeEscapeSequence reads an escape sequence following ESC (0x1b).
// It translates Up/Down arrows to keyUp/keyDown, ignores other sequences,
// and returns (_, false) for a standalone Esc keypress.
func consumeEscapeSequence(fd int) (byte, bool) {
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, 20)
	if err != nil || n == 0 || fds[0].Revents&unix.POLLIN == 0 {
		return 0, false
	}
	var seq [16]byte
	nr, _ := unix.Read(fd, seq[:])
	if nr >= 2 && (seq[0] == '[' || seq[0] == 'O') {
		switch seq[1] {
		case 'A':
			return keyUp, true
		case 'B':
			return keyDown, true
		}
	}
	return 0, true
}
