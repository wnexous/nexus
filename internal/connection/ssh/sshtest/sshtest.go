// Package sshtest is an SSH server for tests. It runs no commands: "fail"
// writes to stderr and exits with 3, "big" writes more than is kept, "sleep"
// never ends, and anything else is answered with "ran: " and the command.
// It answers the scripts of jobs (see package ssh) as a server would: a job
// of "sleep" runs until Finish, and the others end at once in the same way.
// Asked what it uses, it is a small Linux with 1000 kB of memory.
// Files are kept, as Upload and Download copy them: "mkdir -p -- 'dir' &&
// cat > 'path'" keeps the input, and "cat -- 'path'" writes it.
package sshtest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

type Server struct {
	Host    string
	Port    int
	HostKey ssh.PublicKey

	mu       sync.Mutex
	password string
	keys     [][]byte
	commands []string
	files    map[string][]byte
	jobs     map[string]*job
	finished bool
}

// job is a job as the scripts see it.
type job struct {
	command string
	killed  bool
}

// Jobs returns the commands of the jobs started, by id.
func (s *Server) Jobs() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for id, j := range s.jobs {
		out[id] = j.command
	}
	return out
}

// Finish ends the jobs of "sleep", now and from now on.
func (s *Server) Finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finished = true
}

// Killed tells whether a job was killed.
func (s *Server) Killed(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jobs[id] != nil && s.jobs[id].killed
}

// octal is a byte as the line that sets the environment has it.
var octal = regexp.MustCompile(`\\0[0-7]{3}`)

// script answers a script of jobs: its first line says which.
func (s *Server) script(ch ssh.Channel, line string) {
	fields := strings.Fields(line) // # nexus-job <what> <id> ...
	what, id := fields[2], fields[3]
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jobs == nil {
		s.jobs = map[string]*job{}
	}
	j := s.jobs[id]
	switch {
	case what == "start":
		s.mu.Unlock()
		command, _ := io.ReadAll(ch)
		s.mu.Lock()
		if len(fields) > 4 && fields[4] == "env" { // its first line sets the environment
			line, rest, _ := strings.Cut(string(command), "\n")
			command = []byte(rest + " with " + octal.ReplaceAllStringFunc(line, func(b string) string {
				n, _ := strconv.ParseUint(b[2:], 8, 8)
				return string([]byte{byte(n)})
			}))
		}
		if string(command) == "nohome" {
			ch.Stderr().Write([]byte("mkdir: cannot create directory: Permission denied"))
			return
		}
		s.jobs[id] = &job{command: string(command)}
		ch.Write([]byte("nexus-job-started\n"))
	case what == "kill":
		if j != nil {
			j.killed = true
		}
		ch.Write([]byte("nexus-job-killed\n"))
	case j == nil:
		ch.Write([]byte("nexus-job-none\n"))
	default: // wait
		status, out, errs := "nexus-job-done 0", "ran: "+j.command+"\n", ""
		switch {
		case j.killed || j.command == "vanish":
			status, out = "nexus-job-lost", ""
		case j.command == "sleep" && !s.finished:
			status, out, errs = "nexus-job-running", "", "frame= 120 fps=30\rframe= 240 fps=30\n"
		case j.command == "fail":
			status, out, errs = "nexus-job-done 3", "", "oops\n"
		}
		ch.Write([]byte(status + "\nnexus-job-out\n" + out + "\nnexus-job-end-out\nnexus-job-err\n" + errs + "\nnexus-job-end-err\n"))
	}
}

// File is what was written to a path, or nil.
func (s *Server) File(path string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.files[path]
}

// Put puts a file on the server.
func (s *Server) Put(path string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.files == nil {
		s.files = map[string][]byte{}
	}
	s.files[path] = data
}

// unquote undoes the quotes of a word without '.
func unquote(word string) string { return strings.Trim(word, "'") }

// New starts a server that takes password, if not empty, until the test ends.
func New(t testing.TB, password string) *Server {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s := &Server{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, HostKey: signer.PublicKey(), password: password}
	config := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.password != "" && string(p) == s.password {
				return nil, nil
			}
			return nil, ssh.ErrNoAuth
		},
		PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, allowed := range s.keys {
				if bytes.Equal(allowed, k.Marshal()) {
					return nil, nil
				}
			}
			return nil, ssh.ErrNoAuth
		},
	}
	config.AddHostKey(signer)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn, config)
		}
	}()
	return s
}

// Allow lets in whoever has the key of an authorized_keys line.
func (s *Server) Allow(t testing.TB, line string) {
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = append(s.keys, key.Marshal())
}

// Commands returns the commands received so far.
func (s *Server) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.commands...)
}

func (s *Server) Addr() string { return net.JoinHostPort(s.Host, strconv.Itoa(s.Port)) }

func (s *Server) serve(conn net.Conn, config *ssh.ServerConfig) {
	defer conn.Close()
	sc, chans, reqs, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	closed := make(chan struct{})
	go func() { sc.Wait(); close(closed) }()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			nc.Reject(ssh.UnknownChannelType, "only sessions")
			continue
		}
		ch, requests, err := nc.Accept()
		if err != nil {
			return
		}
		go func() {
			for req := range requests {
				if req.Type != "exec" || len(req.Payload) < 4 {
					req.Reply(false, nil)
					continue
				}
				req.Reply(true, nil)
				command := string(req.Payload[4:])
				s.mu.Lock()
				s.commands = append(s.commands, command)
				s.mu.Unlock()
				go s.run(ch, command, closed)
			}
		}()
	}
}

func (s *Server) run(ch ssh.Channel, command string, closed <-chan struct{}) {
	defer ch.Close()
	status := 0
	_, upload, isUpload := strings.Cut(command, "cat > ")
	switch {
	case strings.HasPrefix(command, "# nexus-job "):
		line, _, _ := strings.Cut(command, "\n")
		s.script(ch, line)
	case isUpload:
		data, _ := io.ReadAll(ch)
		s.mu.Lock()
		if s.files == nil {
			s.files = map[string][]byte{}
		}
		s.files[unquote(upload)] = data
		s.mu.Unlock()
	case strings.HasPrefix(command, "cat -- "):
		s.mu.Lock()
		data, ok := s.files[unquote(strings.TrimPrefix(command, "cat -- "))]
		s.mu.Unlock()
		if !ok {
			ch.Stderr().Write([]byte("cat: No such file or directory"))
			status = 1
		}
		ch.Write(data)
	case command == "sleep":
		<-closed
		return
	case command == "fail":
		ch.Stderr().Write([]byte("oops"))
		status = 3
	case command == "big":
		ch.Write([]byte(strings.Repeat("x", 30_000)))
	case strings.HasPrefix(command, "echo '== host'"): // what it uses, see ssh.UsageCommand
		ch.Write([]byte("== host\nbox\n== cpus\n4\n== memory\nMemTotal: 1000 kB\nMemAvailable: 400 kB\n"))
	default:
		ch.Write([]byte("ran: " + command))
	}
	ch.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, uint32(status)))
}
