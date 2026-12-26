package wg

import (
	"bufio"
	"encoding/base64"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/pkg/errors"

	"github.com/zeropsio/zcli/src/i18n"
)

// The helpers of the root commands of Windows have no build tag, so that tests on any system check them.

// psQuote quotes a value for PowerShell. PowerShell also takes the typographic single quotes as quotes, so each of them is doubled too.
func psQuote(s string) string {
	var b strings.Builder
	b.WriteString("'")
	for _, r := range s {
		if strings.ContainsRune("'\u2018\u2019\u201a\u201b", r) {
			b.WriteRune(r)
		}
		b.WriteRune(r)
	}
	b.WriteString("'")
	return b.String()
}

// The Windows error codes of an approval that was refused, and of a process without a desktop to ask on.
const (
	errorCancelled                        = 1223
	errorRequiresInteractiveWindowStation = 1459
)

// encodeCommand encodes a script for powershell -EncodedCommand, which takes UTF-16LE in base64, so paths with any characters pass unchanged.
func encodeCommand(script string) string {
	units := utf16.Encode([]rune(script))
	b := make([]byte, 0, len(units)*2)
	for _, u := range units {
		b = append(b, byte(u), byte(u>>8))
	}
	return base64.StdEncoding.EncodeToString(b)
}

func elevationError(err error, out string) error {
	out = strings.TrimSpace(out)
	if rest, ok := strings.CutPrefix(out, "code "); ok {
		code, message, _ := strings.Cut(rest, " ")
		switch n, _ := strconv.Atoi(code); n {
		case errorCancelled:
			return errors.New(i18n.T(i18n.VpnWindowsApprovalRefused))
		case errorRequiresInteractiveWindowStation:
			return errors.New(i18n.T(i18n.VpnWindowsNoDesktop))
		}
		return errors.New(i18n.T(i18n.VpnWindowsNotStarted, message))
	}
	if out != "" {
		return errors.New(out)
	}
	return errors.WithStack(err)
}

// readResults reads the line of each step. A step without a line did not run, because the script ended before it.
func readResults(path string, count int) []error {
	errs := make([]error, count)
	f, err := os.Open(path)
	lines := 0
	if err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() && lines < count {
			line := strings.TrimPrefix(scanner.Text(), "\ufeff")
			if message, ok := strings.CutPrefix(line, "error "); ok {
				errs[lines] = errors.New(message)
			}
			lines++
		}
	}
	for i := lines; i < count; i++ {
		errs[i] = errors.New(i18n.T(i18n.VpnWindowsStepNotRun))
	}
	return errs
}
