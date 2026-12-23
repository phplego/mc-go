package editor

import (
	"bufio"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Dictionaries returns Aspell's installed dictionaries in its native order.
func Dictionaries() ([]string, error) {
	data, err := exec.Command("aspell", "dump", "dicts").Output()
	return strings.Fields(string(data)), err
}

// CheckSpelling keeps one Aspell session for the pass. Sending one word
// at a time lets Cancel stop immediately, and replacements never invalidate
// offsets for subsequent words. The callback returns the selected action.
func (b *Buffer) CheckSpelling(lang string, all bool, choose func(int, int, []string) (string, string)) (err error) {
	cmd := exec.Command("aspell", "-a", "--encoding=utf-8", "--lang="+lang)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var diagnostic strings.Builder
	cmd.Stderr = &diagnostic
	if err = cmd.Start(); err != nil {
		return err
	}

	// Close the input before waiting. Aspell exits on EOF and may
	// report a dictionary write error only when the session ends.
	defer func() {
		in.Close()
		if exit := cmd.Wait(); exit != nil {
			if message := strings.TrimSpace(diagnostic.String()); message != "" {
				err = errors.New(message)
			} else if err == nil {
				err = exit
			}
		}
	}()
	reply := bufio.NewScanner(out)
	if !reply.Scan() {
		return errors.New("Missing Aspell greeting")
	}
	pos := b.Pos
	if all && strings.Contains(b.Text[:pos], "\n") {
		pos = 0
	}
	for pos < len(b.Text) {
		if all {
			// File checking ignores single characters and begins inside a
			// word. A check at the cursor also accepts the first character.
			for pos < len(b.Text) && strings.IndexByte(wordDelimiters, b.Text[pos]) >= 0 {
				pos++
			}
			if pos == len(b.Text) {
				break
			}
			pos++
		}
		start := strings.LastIndexAny(b.Text[:pos], wordDelimiters) + 1
		end := strings.IndexAny(b.Text[pos:], wordDelimiters)
		if end < 0 {
			end = len(b.Text)
		} else {
			end += pos
		}
		if end == pos {
			if all {
				continue
			}
			return nil
		}
		word := b.Text[start:end]
		// The ^ prefix forces data mode even if the input starts with an
		// Aspell protocol command. An empty line terminates each answer.
		if _, err = fmt.Fprintln(in, "^"+word); err != nil {
			return err
		}
		var choices []string
		for {
			if !reply.Scan() {
				return errors.New("Incomplete Aspell response")
			}
			line := reply.Text()
			if line == "" {
				break
			}
			if _, list, ok := strings.Cut(line, ": "); ok && len(choices) == 0 {
				choices = strings.Split(list, ", ")
			}
		}
		pos = end
		if len(choices) > 0 {
			if all {
				// MC moves inside the word before opening the question.
				// Keep the cursor on a character boundary for UTF-8.
				b.Pos = start
				b.Pos = b.Next(1)
			}
			action, replacement := choose(start, end, choices)
			b.Pos = end
			switch action {
			case "Cancel":
				return nil
			case "Add word":
				// * updates this session and # flushes the personal dictionary.
				if _, err = fmt.Fprintf(in, "*%s\n#\n", word); err != nil {
					return err
				}
			case "Replace":
				b.Replace(start, end, replacement)
				pos = b.Pos
			}
		}
		if !all {
			return nil
		}
	}
	if all {
		b.Pos = len(b.Text)
	}
	return nil
}
