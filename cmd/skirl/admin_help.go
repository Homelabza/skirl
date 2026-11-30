// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
)

// adminHelp is what "skirl <group> <sub> -h" prints for each account and
// topic command (docs/specs/T3.md, item 15): its arguments and what it does.
// Every command in adminCommands has one (TestHelpFlagOnEveryCommand).
var adminHelp = map[string]struct{ args, text string }{
	"user add": {"<username> [--admin] [--can-create-topics=true|false] [--password-stdin]",
		"Adds a person. It asks for the password twice on the terminal (8 characters at least);\n" +
			"--password-stdin reads one line from the input instead. --admin makes them an admin.\n" +
			"Whether they may create topics follows the setting \"New people may create topics\"\n" +
			"(Admin → Settings → New topics and people) unless --can-create-topics=true or =false\n" +
			"says otherwise."},
	"user list": {"", "Lists everyone, with their role, whether they may create topics, whether they are\ndisabled, and when they were added."},
	"user passwd": {"<username> [--password-stdin]",
		"Sets a new password and signs that person out everywhere. It asks twice on the terminal;\n--password-stdin reads one line from the input instead."},
	"user disable": {"<username>", "Signs the person out everywhere and stops their tokens until they are enabled again.\nThe last active admin cannot be disabled."},
	"user enable":  {"<username>", "Lets a disabled person sign in again; their tokens work again."},
	"user delete": {"<username>",
		"Deletes a person with their sessions, tokens, devices and access to topics. The messages\nthey sent and their files stay. It cannot be undone; the last active admin cannot be deleted."},
	"token create": {"<username> --name <label> [--topic <topic>] [--read] [--publish] [--expires <duration>]",
		"Makes a token for a person and prints it, once, and nothing else. It needs --name, and\n--read, --publish or both. --topic limits it to one topic; --expires ends it (12 hours, 30 days)."},
	"token list":   {"[<username>]", "Lists the tokens, everyone's or one person's, with their ID."},
	"token revoke": {"<id>", "Ends a token for good, by its ID from skirl token list."},
	"topic list":   {"", "Lists the topics, with their visibility, retention and who made them."},
	"topic set": {"<topic> [--visibility private|public_read|public_write|public] [--retention-days N]",
		"Changes who may use a topic without signing in, and how many days its messages are\nkept (1 to 3650)."},
	"topic grant":   {"<topic> <username> [--read] [--publish]", "Lets one person read a topic, send to it, or both. Given again, it replaces what they had."},
	"topic revoke":  {"<topic> <username>", "Takes a person's access to a topic away; from the member who made it, the topic too."},
	"template list": {"", "Lists the built-in templates and your own, and which of yours replace a built-in one."},
	"template show": {"<name>", "Prints a template as a file you can edit and set again: yours, or the built-in one."},
	"template set": {"<name> --file <template.yml> [--force]\n   or: skirl template set <name> [--title <file>] [--message <file>] [--priority <file>] [--force]",
		"Saves a template from a whole template file (YAML), or each part from its own file.\n" +
			"A template named like a built-in one replaces it (deleting it brings the built-in back).\n" +
			"When one of your templates has that name already, it asks on the terminal before it\n" +
			"replaces it, and --force replaces it without asking. Without a terminal to ask on (in\n" +
			"a script, or with the input from a file or a pipe) it refuses unless --force is given."},
	"template delete": {"<name>", "Deletes one of your templates; a built-in one it replaced is back."},
}

// printAdminHelp writes one command's usage and flags.
func printAdminHelp(w io.Writer, name string, fs *flag.FlagSet) {
	h := adminHelp[name]
	fmt.Fprintf(w, "Usage: skirl %s %s\n\n%s\n\n", name, strings.TrimSpace(h.args+" [--data-dir DIR]"), h.text)
	fmt.Fprintln(w, "It opens the database in --data-dir (env SKIRL_DATA_DIR, default ./data), whether or not the server is running.")
	fmt.Fprintln(w, "\nFlags:")
	printFlags(w, fs)
}

// flagArgs names what a flag takes, in the help.
var flagArgs = map[string]string{
	"data-dir": "DIR", "retention-days": "N", "listen": "ADDR", "timeout": "DURATION", "expires": "DURATION",
	"file": "FILE", "title": "FILE", "message": "FILE", "priority": "FILE", "name": "LABEL",
}

// printFlags lists a flag set as --name, with what it takes and its default.
func printFlags(w io.Writer, fs *flag.FlagSet) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fs.VisitAll(func(f *flag.Flag) {
		name := "--" + f.Name
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !b.IsBoolFlag() {
			arg, ok := flagArgs[f.Name]
			if !ok {
				arg = strings.ToUpper(f.Name)
			}
			name += " " + arg
		}
		usage := f.Usage
		if f.DefValue != "" && f.DefValue != "false" {
			usage += " (default " + f.DefValue + ")"
		}
		fmt.Fprintf(tw, "  %s\t%s\n", name, usage)
	})
	_ = tw.Flush()
}

// optBool is a true-or-false flag that knows whether it was given, so the
// default can come from elsewhere (a setting).
type optBool struct{ set, v bool }

func (b *optBool) String() string {
	if b == nil || !b.set {
		return ""
	}
	return strconv.FormatBool(b.v)
}

func (b *optBool) Set(s string) error {
	v, err := strconv.ParseBool(s)
	if err != nil {
		return errors.New("want true or false")
	}
	b.v, b.set = v, true
	return nil
}

func (b *optBool) IsBoolFlag() bool { return true }

// optInt is a number flag that knows whether it was given, so 0 can be
// refused rather than taken for "not given".
type optInt struct {
	set bool
	v   int
}

func (n *optInt) String() string {
	if n == nil || !n.set {
		return ""
	}
	return strconv.Itoa(n.v)
}

func (n *optInt) Set(s string) error {
	v, err := strconv.Atoi(s)
	if err != nil {
		return errors.New("want a whole number")
	}
	n.v, n.set = v, true
	return nil
}
