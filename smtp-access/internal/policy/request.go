package policy

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/tcp"
)

// request has the attributes that this service uses. An absent one is empty.
type request struct {
	kind, state, instance, sender, recipient, client string
}

// readRequest reads lines "name=value" up to an empty line.
func readRequest(reader *bufio.Reader) (request, error) {
	var r request
	fields := map[string]*string{
		"request": &r.kind, "protocol_state": &r.state, "instance": &r.instance,
		"sender": &r.sender, "recipient": &r.recipient, "client_address": &r.client,
	}
	for size := 0; ; {
		line, err := readLine(reader, tcp.MaxRequest-size)
		if err != nil {
			if errors.Is(err, io.EOF) && size > 0 {
				err = io.ErrUnexpectedEOF
			}
			return request{}, err
		}
		size += len(line) + 1
		if len(line) == 0 {
			return r, nil
		}
		name, value, found := bytes.Cut(line, []byte("="))
		if !found || len(name) == 0 {
			return request{}, fmt.Errorf("line %.80q has no name", line)
		}
		if field := fields[string(name)]; field != nil {
			*field = string(value)
		}
	}
}

// readLine gives the line without its end. It never reads more than the limit into memory.
func readLine(reader *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		part, err := reader.ReadSlice('\n')
		if len(line)+len(part) > limit {
			return nil, errors.New("the request is too large")
		}
		line = append(line, part...)
		switch {
		case err == nil:
			return line[:len(line)-1], nil
		case errors.Is(err, io.EOF) && len(line) > 0:
			return nil, io.ErrUnexpectedEOF
		case !errors.Is(err, bufio.ErrBufferFull):
			return nil, err
		}
	}
}
