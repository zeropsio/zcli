package printer

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/uxBlock/models/table"
)

type Format string

const (
	FormatTable Format = "table"
	FormatJSON  Format = "json"
)

func (p Printer) WithFormat(value string) (Printer, error) {
	switch format := Format(strings.ToLower(value)); format {
	case FormatTable, FormatJSON:
		p.format = format
		return p, nil
	}
	return p, errors.New(i18n.T(i18n.FormatInvalid, value))
}

// PrintList prints a list in the format of the printer: the table for people, the items themselves as JSON for scripts.
func PrintList[T any](p Printer, items []T, header *table.Row, body *table.Body) error {
	if p.format != FormatJSON {
		_, err := fmt.Fprintln(p.out, table.Render(body, table.WithHeader(header)))
		return err
	}

	// A nil slice is encoded as null, a script expects an empty array.
	if items == nil {
		items = []T{}
	}
	encoder := json.NewEncoder(p.out)
	encoder.SetIndent("", "  ")
	// Keeps characters like & and < readable, the output is not embedded in HTML.
	encoder.SetEscapeHTML(false)
	return encoder.Encode(items)
}
