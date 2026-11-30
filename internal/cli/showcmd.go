package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/orangehill/driftgate/internal/config"
	"github.com/orangehill/driftgate/internal/report"
	"github.com/orangehill/driftgate/internal/snapshot"
)

// showCmd prints one stored response: its record as it is kept, then its
// body. A private body is shown only with --show-private, on this machine;
// nothing is written.
func showCmd(args []string, out, errOut io.Writer) (int, error) {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	cfg := fs.String("config", "", "")
	showPrivate := fs.Bool("show-private", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return 0, err
	}
	if len(pos) != 2 {
		return 0, usageErr("show")
	}
	p, err := config.Load(*cfg)
	if err != nil {
		return 0, configErr("%v", err)
	}
	set, name, err := resolve(p, pos[0])
	if err != nil {
		return 0, err
	}
	meta, err := set.Meta()
	if err != nil {
		return 0, envErr(err)
	}
	if err := refuseIncomplete(meta, name); err != nil {
		return 0, err
	}
	finish := func() error { return nil }
	if b, ok := strings.CutPrefix(name, "baseline:"); ok {
		if finish, err = checkBaselineReading(p, set, b); err != nil {
			return 0, err
		}
	}
	if !snapshot.SimpleName(pos[1]) {
		return 0, configErr("%q is not a request ID", pos[1])
	}
	rec, err := set.Record(pos[1])
	if err != nil {
		return 0, envErr(err)
	}
	if rec == nil {
		return 0, configErr("%s has no response for %s", name, pos[1])
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return 0, err
	}
	fmt.Fprintf(out, "%s\n\n", raw)
	if rec.Error != "" {
		return ExitClean, finish()
	}
	if rec.Body.Storage == snapshot.Private && !*showPrivate {
		fmt.Fprintf(out, "private body, %d bytes: --show-private shows it\n", rec.Body.Size)
		return ExitClean, finish()
	}
	if rec.Body.Storage == snapshot.Private {
		if err := privateKeys(p, []string{rec.ID}, false, namedSet{set, name}); err != nil {
			return 0, err
		}
		fmt.Fprintln(errOut, "showing a private body: on your own machine only")
	}
	body, err := set.Body(rec)
	if err != nil {
		return 0, envErr(err)
	}
	if err := finish(); err != nil {
		return 0, err
	}
	writeBody(out, body)
	return ExitClean, nil
}

// writeBody prints a body: indented when it is JSON, as it is when it is
// text, and its size otherwise. Each line goes through Printable, so a
// control character of a response never reaches the terminal.
func writeBody(out io.Writer, body []byte) {
	var b bytes.Buffer
	switch {
	case json.Indent(&b, body, "", "  ") == nil:
		body = b.Bytes()
	case utf8.Valid(body) && !bytes.ContainsRune(body, 0):
	default:
		fmt.Fprintf(out, "<%d bytes, not text>\n", len(body))
		return
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(body), "\n"), "\n") {
		fmt.Fprintln(out, report.Printable(strings.TrimSuffix(line, "\r")))
	}
}
