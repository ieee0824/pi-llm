// Package testboard provides an in-memory guest for the host protocol tests.
package testboard

import (
	"bufio"
	"io"
	"net"
	"testing"
	"time"
)

// Connect requires exactly the given [command, reply] sequence, including
// its line endings. An empty command lets the guest speak first, and an
// empty reply simulates a connection lost immediately after the command.
func Connect(t *testing.T, steps ...[2]string) net.Conn {
	t.Helper()
	client, server := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer server.Close()
		r := bufio.NewReader(server)
		for i, step := range steps {
			server.SetDeadline(time.Now().Add(3 * time.Second))
			if step[0] != "" {
				line, err := r.ReadString('\n')
				if err != nil || line != step[0]+"\n" {
					t.Errorf("step %d got %.130q want %.130q, error %v", i, line, step[0], err)
					return
				}
			}
			if step[1] != "" {
				if _, err := io.WriteString(server, step[1]+"\n"); err != nil {
					t.Errorf("step %d: %v", i, err)
					return
				}
			}
		}
		if len(steps) > 0 && steps[len(steps)-1][1] != "" {
			if _, err := r.ReadByte(); err == nil {
				t.Error("extra command after scripted reply")
			}
		}
	}()
	t.Cleanup(func() { client.Close(); <-done })
	return client
}
