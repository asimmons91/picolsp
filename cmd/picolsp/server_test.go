package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestParseServerArgsAndLogFile(t *testing.T) {
	opts, err := parseServerArgs([]string{"--stdio", "--log-level=debug", "--log-file", "out.log", "--tcp=127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.stdio || opts.logLevel != "debug" || opts.logFile != "out.log" || opts.tcp != "127.0.0.1:0" {
		t.Fatalf("opts = %+v", opts)
	}
	for _, bad := range [][]string{
		{"--log-level"}, {"--log-level", "verbose"}, {"--log-file"}, {"--log-file="},
		{"--tcp"}, {"--tcp="}, {"--tcp", ""}, {"--bogus"},
	} {
		if _, err := parseServerArgs(bad); err == nil {
			t.Errorf("parseServerArgs(%v) succeeded, want error", bad)
		}
	}
	logPath := filepath.Join(t.TempDir(), "server.log")
	if err := os.WriteFile(logPath, []byte("previous session\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	logger, closeLog, err := openServerLogger(serverOptions{logLevel: "info", logFile: logPath}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	logger.Print("hello log")
	closeLog()
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "previous session") || !strings.Contains(string(data), "hello log") {
		t.Fatalf("log file = %q", data)
	}
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"--bogus"}, strings.NewReader(""), &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "unknown server option") {
		t.Fatalf("unknown flag exit=%d stderr=%q", code, stderr.String())
	}
}

func lspFrame(payload string) []byte {
	return []byte(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(payload), payload))
}

func readLSPFrame(r *bufio.Reader) (map[string]any, error) {
	length := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "content-length:") {
			n, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(line, ":", 2)[1]))
			if err != nil {
				return nil, err
			}
			length = n
		}
	}
	if length < 0 {
		return nil, fmt.Errorf("missing Content-Length")
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	var msg map[string]any
	if err := json.Unmarshal(body, &msg); err != nil {
		return nil, err
	}
	return msg, nil
}

func buildPicolsp(t *testing.T, dir string) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go tool unavailable")
	}
	bin := filepath.Join(dir, testExeName("picolsp-test-bin"))
	cmd := exec.Command("go", "build", "-o", bin, ".")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build picolsp: %v\n%s", err, out)
	}
	return bin
}

func TestSubprocessStdioSmoke(t *testing.T) {
	dir := t.TempDir()
	bin := buildPicolsp(t, dir)
	root := filepath.Join(dir, "root")
	writeCLIFile(t, filepath.Join(root, "game.p8"), "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\n")
	logPath := filepath.Join(dir, "picolsp.log")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--stdio", "--log-level", "debug", "--log-file", logPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(stdout)
	initParams := map[string]any{
		"processId": nil,
		"capabilities": map[string]any{
			"general": map[string]any{"positionEncodings": []string{"utf-16", "utf-8"}},
		},
		"workspaceFolders": []map[string]any{{"uri": source.FileURI(root), "name": "root"}},
	}
	initReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": initParams,
	})
	if _, err := stdin.Write(lspFrame(string(initReq))); err != nil {
		t.Fatal(err)
	}
	var initResp map[string]any
	for {
		msg, err := readLSPFrame(reader)
		if err != nil {
			t.Fatalf("reading initialize response: %v (stderr=%q)", err, stderr.String())
		}
		if id, ok := msg["id"].(float64); ok && int(id) == 1 {
			initResp = msg
			break
		}
	}
	result, ok := initResp["result"].(map[string]any)
	if !ok {
		t.Fatalf("initialize response = %+v", initResp)
	}
	caps, _ := result["capabilities"].(map[string]any)
	if caps["positionEncoding"] != "utf-8" || caps["hoverProvider"] != true {
		t.Fatalf("capabilities = %+v", caps)
	}
	serverInfo, _ := result["serverInfo"].(map[string]any)
	if serverInfo["name"] != "picolsp" {
		t.Fatalf("serverInfo = %+v", serverInfo)
	}
	// Send initialized and wait for the initial publishDiagnostics
	// notification to exercise the notification/refresh path.
	_, _ = stdin.Write(lspFrame(`{"jsonrpc":"2.0","method":"initialized","params":{}}`))
	sawDiag := false
	for !sawDiag {
		msg, err := readLSPFrame(reader)
		if err != nil {
			t.Fatalf("reading publishDiagnostics: %v (stderr=%q)", err, stderr.String())
		}
		if msg["method"] == "textDocument/publishDiagnostics" {
			params, _ := msg["params"].(map[string]any)
			if uriStr, _ := params["uri"].(string); strings.Contains(uriStr, "game.p8") {
				sawDiag = true
			}
		}
	}
	shutdownReq := `{"jsonrpc":"2.0","id":2,"method":"shutdown","params":null}`
	if _, err := stdin.Write(lspFrame(shutdownReq)); err != nil {
		t.Fatal(err)
	}
	for {
		msg, err := readLSPFrame(reader)
		if err != nil {
			t.Fatalf("reading shutdown response: %v (stderr=%q)", err, stderr.String())
		}
		if id, ok := msg["id"].(float64); ok && int(id) == 2 {
			break
		}
	}
	if _, err := stdin.Write(lspFrame(`{"jsonrpc":"2.0","method":"exit"}`)); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("server exit: %v (stderr=%q)", err, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty (logs go to log file)", stderr.String())
	}
	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logData), "initialized notification handled") ||
		!strings.Contains(string(logData), "initialized with 1 workspace folders") {
		t.Fatalf("debug log = %q", logData)
	}
}

func TestSubprocessMalformedFrameDoesNotCrash(t *testing.T) {
	dir := t.TempDir()
	bin := buildPicolsp(t, dir)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--stdio")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := stdin.Write(lspFrame(`{"jsonrpc":"2.0",`)); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()
	err = cmd.Wait()
	if err == nil {
		t.Fatal("malformed frame exited 0, want non-zero")
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want no frames", stdout.String())
	}
	if strings.Contains(stderr.String(), "panic") {
		t.Fatalf("server panicked: %q", stderr.String())
	}
	var exitErr *exec.ExitError
	if !strings.Contains(fmt.Sprint(err), "exit status") && !asExitError(err, &exitErr) {
		t.Fatalf("unexpected wait error: %v", err)
	}
}

func asExitError(err error, target **exec.ExitError) bool {
	e, ok := err.(*exec.ExitError)
	if ok {
		*target = e
	}
	return ok
}

func TestTCPListenerServesSequentialSessions(t *testing.T) {
	dir := t.TempDir()
	bin := buildPicolsp(t, dir)
	logPath := filepath.Join(dir, "tcp.log")
	cmd := exec.Command(bin, "--log-level", "info", "--log-file", logPath, "--tcp", "127.0.0.1:0")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	var addr string
	deadline := time.Now().Add(5 * time.Second)
	for addr == "" {
		data, _ := os.ReadFile(logPath)
		if m := regexp.MustCompile(`listening on ([0-9]+\.[0-9]+\.[0-9]+\.[0-9]+:[0-9]+)`).FindSubmatch(data); m != nil {
			addr = string(m[1])
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for tcp listener address in log %q", data)
		}
		time.Sleep(20 * time.Millisecond)
	}
	runSession := func(idBase int) {
		t.Helper()
		conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err != nil {
			t.Fatalf("dial %s: %v", addr, err)
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		reader := bufio.NewReader(conn)
		initReq := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"initialize","params":{"processId":null,"capabilities":{}}}`, idBase)
		if _, err := conn.Write(lspFrame(initReq)); err != nil {
			t.Fatal(err)
		}
		for {
			msg, err := readLSPFrame(reader)
			if err != nil {
				t.Fatalf("reading initialize response: %v", err)
			}
			if id, ok := msg["id"].(float64); ok && int(id) == idBase {
				break
			}
		}
		shutdownReq := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"shutdown","params":null}`, idBase+1)
		if _, err := conn.Write(lspFrame(shutdownReq)); err != nil {
			t.Fatal(err)
		}
		for {
			msg, err := readLSPFrame(reader)
			if err != nil {
				t.Fatalf("reading shutdown response: %v", err)
			}
			if id, ok := msg["id"].(float64); ok && int(id) == idBase+1 {
				break
			}
		}
		if _, err := conn.Write(lspFrame(`{"jsonrpc":"2.0","method":"exit"}`)); err != nil {
			t.Fatal(err)
		}
	}
	runSession(1)
	runSession(10)
}
