//go:build linux || darwin

package firetv

import (
	"encoding/binary"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A small part of the TV's sh: words with quotes, lists (; && ||), pipes, the redirections that Rimokon's commands
// have, and $?. Anything else is refused and noted (State.Unknown), so that a test sees a command that nobody
// has taught this TV. Nothing is ever run on this computer.

// reply is what a command says, and its exit status.
type reply struct {
	out, err string
	code     int
	exit     bool   // the line ends here
	said     string // a whole line's out and err, in the order they came
}

func says(out string) reply { return reply{out: out} }
func fails(code int, err string) reply {
	return reply{err: err + "\n", code: code}
}

// run runs a line for a service, and gives the bytes it answers with. then is what comes of the connection after
// them (TV.Breaks).
func (s *Sim) run(line string, how service) (out []byte, then string) {
	s.mu.Lock()
	wait := time.Duration(s.st.SlowMS) * time.Millisecond
	s.st.Lines = append(s.st.Lines, line)
	s.mu.Unlock()
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-s.done:
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.script(line)
	switch {
	case how.v2:
		out = slices.Concat(frame(1, r.out), frame(2, r.err), frame(3, string([]byte{byte(r.code)})))
	case how.raw || s.st.FireOS > 5:
		out = []byte(r.said)
	default: // Android 5 gives each command a terminal
		out = []byte(strings.ReplaceAll(r.said, "\n", "\r\n"))
	}
	if then = s.st.Breaks; then != "" {
		s.st.Breaks = ""
		out = out[:len(out)/2]
	}
	return out, then
}

// frame is a message of the shell's own protocol (nothing for no data, but for the exit status).
func frame(id byte, data string) []byte {
	if data == "" {
		return nil
	}
	b := binary.LittleEndian.AppendUint32([]byte{id}, uint32(len(data)))
	return append(b, data...)
}

func (s *Sim) unknown(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Unknown = append(s.st.Unknown, what)
}

// token is a word, or an operator of the shell.
type token struct {
	text string
	op   bool
}

// status stands for $? in a word, until the word is used. (No line has a NUL: it would end the service's name.)
const status = "\x00?"

var errSyntax = errors.New("a part of the shell's language that the simulated TV doesn't have")

var operators = []string{"2>&1", "2>/dev/null", ">/dev/null", "</dev/null", "&&", "||", ";", "|", "\n"}

func tokens(line string) ([]token, error) {
	var out []token
	var word strings.Builder
	in := false // in a word
	end := func() {
		if in {
			out = append(out, token{text: word.String()})
			word.Reset()
			in = false
		}
	}
	for i := 0; i < len(line); {
		rest := line[i:]
		if op := operatorIn(rest); op != "" && (!in || op[0] != '2') {
			end()
			out = append(out, token{op, true})
			i += len(op)
			continue
		}
		switch c := rest[0]; c {
		case ' ', '\t', '\r':
			end()
			i++
			continue
		case '\'':
			quoted, _, closed := strings.Cut(rest[1:], "'")
			if !closed {
				return nil, errSyntax
			}
			word.WriteString(quoted)
			i += len(quoted) + 2
		case '"':
			quoted, _, closed := strings.Cut(rest[1:], `"`)
			if !closed || strings.ContainsAny(strings.ReplaceAll(quoted, "$?", ""), "$`\\") {
				return nil, errSyntax
			}
			word.WriteString(strings.ReplaceAll(quoted, "$?", status))
			i += len(quoted) + 2
		case '$':
			if !strings.HasPrefix(rest, "$?") {
				return nil, errSyntax
			}
			word.WriteString(status)
			i += 2
		case '&', '<', '>', '`', '\\', '(', ')', '*', '?', '[', ']', '!', '{', '}', '#', '~':
			return nil, errSyntax
		default:
			word.WriteByte(c)
			i++
		}
		in = true
	}
	end()
	return out, nil
}

func operatorIn(rest string) string {
	for _, op := range operators {
		if strings.HasPrefix(rest, op) {
			return op
		}
	}
	return ""
}

// script runs a line (s.mu held).
func (s *Sim) script(line string) reply {
	toks, err := tokens(line)
	if err != nil {
		s.st.Unknown = append(s.st.Unknown, line)
		r := fails(1, "/system/bin/sh: syntax error: "+err.Error())
		r.said = r.err
		return r
	}
	var all reply
	runs := true // the next command does, by what came before it
	for len(toks) > 0 {
		n := slices.IndexFunc(toks, func(t token) bool { return t.op && slices.Contains([]string{";", "\n", "&&", "||"}, t.text) })
		end := len(toks)
		if n >= 0 {
			end = n
		}
		if runs && end > 0 {
			r := s.pipeline(toks[:end], all.code)
			all = reply{all.out + r.out, all.err + r.err, r.code, r.exit, all.said + r.err + r.out}
			if r.exit {
				break
			}
		}
		if n < 0 {
			break
		}
		switch toks[n].text {
		case "&&":
			runs = all.code == 0
		case "||":
			runs = all.code != 0
		default:
			runs = true
		}
		toks = toks[n+1:]
	}
	return all
}

// pipeline is commands with each one's output as the next one's input. Its status is the last one's.
func (s *Sim) pipeline(toks []token, before int) (all reply) {
	in := ""
	for len(toks) > 0 {
		var words []string
		quiet, quietErr, merged := false, false, false
		i := 0
		for ; i < len(toks) && !(toks[i].op && toks[i].text == "|"); i++ {
			switch t := toks[i]; {
			case !t.op:
				words = append(words, strings.ReplaceAll(t.text, status, strconv.Itoa(before)))
			case t.text == "2>&1":
				merged = !quiet
				quietErr = quiet
			case t.text == "2>/dev/null":
				quietErr = true
			case t.text == ">/dev/null":
				quiet = true
			}
		}
		r := s.command(words, in)
		if merged {
			r.out, r.err = r.out+r.err, ""
		}
		if quiet {
			r.out = ""
		}
		if quietErr {
			r.err = ""
		}
		all.err += r.err
		all.code, all.exit, in = r.code, r.exit, r.out
		toks = toks[min(i+1, len(toks)):]
	}
	all.out = in
	return all
}

// command runs one command with its input.
func (s *Sim) command(words []string, in string) reply {
	if len(words) == 0 {
		return reply{}
	}
	line := strings.Join(words, " ")
	for _, m := range s.st.Missing {
		if strings.HasPrefix(line, m) {
			return fails(1, "Can't find service: "+words[len(words)-1])
		}
	}
	switch words[0] {
	case "echo":
		return says(strings.Join(words[1:], " ") + "\n")
	case "exit":
		code, _ := strconv.Atoi(slices.Concat(words, []string{"0"})[1])
		return reply{code: code & 0xff, exit: true}
	case "grep":
		return s.grep(words[1:], in)
	}
	if s.st.Vega {
		return fails(127, "/bin/sh: "+words[0]+": not found")
	}
	r, known := s.android(words)
	if !known {
		s.st.Unknown = append(s.st.Unknown, line)
	}
	return r
}

// grep has the options that Android's has in every version: -E -F -i -o -q -v and -m.
func (s *Sim) grep(args []string, in string) reply {
	var opts string
	most := -1
	for len(args) > 0 && strings.HasPrefix(args[0], "-") && len(args[0]) > 1 {
		if args[0] == "-m" && len(args) > 1 {
			most, _ = strconv.Atoi(args[1])
			args = args[2:]
			continue
		}
		opts += args[0][1:]
		args = args[1:]
	}
	// Without -E some signs mean themselves, and it's easy to forget which: no command here needs them
	if len(args) != 1 || strings.Trim(opts, "EFioqv") != "" || !strings.ContainsAny(opts, "EF") && strings.ContainsAny(args[0], `+?(){}|\\`) {
		s.st.Unknown = append(s.st.Unknown, "grep "+strings.Join(args, " ")+" with -"+opts)
		return fails(2, "grep: bad arguments")
	}
	pattern := args[0]
	if strings.Contains(opts, "F") {
		pattern = regexp.QuoteMeta(pattern)
	}
	if strings.Contains(opts, "i") {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return fails(2, "grep: bad pattern")
	}
	var out strings.Builder
	found := 0
	for _, line := range strings.SplitAfter(in, "\n") {
		if line == "" || found == most || re.MatchString(strings.TrimSuffix(line, "\n")) == strings.Contains(opts, "v") {
			continue
		}
		found++
		if strings.Contains(opts, "o") {
			for _, m := range re.FindAllString(strings.TrimSuffix(line, "\n"), -1) {
				out.WriteString(m + "\n")
			}
			continue
		}
		out.WriteString(line)
	}
	r := reply{out: out.String()}
	if found == 0 {
		r.code = 1
	}
	if strings.Contains(opts, "q") {
		r.out = ""
	}
	return r
}
