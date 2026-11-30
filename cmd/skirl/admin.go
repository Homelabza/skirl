// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/server"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/textsafe"
)

const adminUsage = `Account and topic commands. They open the database in --data-dir
(env SKIRL_DATA_DIR, default ./data) and work whether or not the server is running.

  skirl user add <username> [--admin] [--can-create-topics=true|false] [--password-stdin]
  skirl user list
  skirl user passwd <username> [--password-stdin]
  skirl user disable|enable <username>
  skirl user delete <username>
  skirl token create <username> --name <label> [--topic <topic>] [--read] [--publish] [--expires <duration>]
  skirl token list [<username>]
  skirl token revoke <id>
  skirl topic list
  skirl topic set <topic> [--visibility private|public_read|public_write|public] [--retention-days N]
  skirl topic grant <topic> <username> [--read] [--publish]
  skirl topic revoke <topic> <username>
  skirl template list
  skirl template show <name>
  skirl template set <name> --file <template.yml> [--force]
  skirl template set <name> [--title <file>] [--message <file>] [--priority <file>] [--force]
  skirl template delete <name>

Without --password-stdin, user add and user passwd ask for the password on the terminal.
token create prints the token, once, and nothing else to stdout.
template set reads a whole template file (YAML, as ntfy's: title, message,
priority, and Skirl's other parts), or each part from its own file. A custom
template named like a built-in replaces it; deleting it brings the built-in back.
It asks before it replaces one of your templates; --force replaces without
asking, and without a terminal to ask on it refuses unless --force is given.
'skirl <command> <subcommand> -h' says more about one of them, with its flags.
`

// errUsage marks a command-line mistake (exit status 2).
var errUsage = errors.New("usage")

func usageErr(format string, a ...any) error {
	return fmt.Errorf("%w: %s", errUsage, fmt.Sprintf(format, a...))
}

// console is where admin commands read and write.
type console struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	getenv func(string) string
	// readSecret reads a line without echo; nil when stdin is not a
	// terminal.
	readSecret func() (string, error)
	// confirm asks a yes-or-no question on the terminal; nil when stdin is
	// not a terminal, so there is nobody to ask.
	confirm func(question string) (bool, error)
}

func newConsole(stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) *console {
	c := &console{stdin: stdin, stdout: stdout, stderr: stderr, getenv: getenv}
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		c.readSecret = func() (string, error) {
			b, err := term.ReadPassword(int(f.Fd()))
			fmt.Fprintln(c.stderr)
			return string(b), err
		}
		c.confirm = func(question string) (bool, error) { return askYes(f, c.stderr, question) }
	}
	return c
}

// askYes writes question and " [y/N] " to out and reads one line from in:
// yes for "y" or "yes", in any case; anything else, an empty line included,
// is no.
func askYes(in io.Reader, out io.Writer, question string) (bool, error) {
	fmt.Fprint(out, question+" [y/N] ")
	line, err := bufio.NewReader(io.LimitReader(in, 64)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

// adminCmd is one admin command after flag parsing.
type adminCmd struct {
	c    *console
	ctx  context.Context
	st   store.Store
	ws   int64
	svc  *auth.Service
	args []string
}

// runAdmin runs "skirl <group> <sub> ...".
func (c *console) runAdmin(group string, args []string) int {
	if len(args) == 0 {
		fmt.Fprint(c.stderr, adminUsage)
		return 2
	}
	if isHelp(args[0]) || args[0] == "help" {
		fmt.Fprint(c.stdout, adminUsage)
		return 0
	}
	sub := args[0]
	fn, ok := adminCommands[group+" "+sub]
	if !ok {
		fmt.Fprintf(c.stderr, "skirl %s: unknown command %q\n\n%s", group, sub, adminUsage)
		return 2
	}
	fs := adminFlagSet(group, sub)
	f := adminFlags{}
	f.define(fs, group, sub)
	pos, err := parseInterspersed(fs, args[1:])
	if errors.Is(err, flag.ErrHelp) {
		printAdminHelp(c.stdout, group+" "+sub, fs)
		return 0
	}
	if err != nil {
		fmt.Fprintf(c.stderr, "skirl %s %s: %v\nRun 'skirl %s %s -h' for usage.\n", group, sub, err, group, sub)
		return 2
	}
	dataDir := fs.Lookup("data-dir").Value.String()
	if !flagGiven(fs, "data-dir") && c.getenv("SKIRL_DATA_DIR") != "" {
		dataDir = c.getenv("SKIRL_DATA_DIR") // the only admin flag with an environment variable
	}

	ctx := context.Background()
	st, ws, err := server.OpenDataDir(ctx, dataDir, version, slog.New(slog.NewTextHandler(c.stderr, nil)))
	if err != nil {
		fmt.Fprintf(c.stderr, "skirl %s %s: %v\n", group, sub, err)
		return 1
	}
	defer st.Close()
	cmd := &adminCmd{c: c, ctx: ctx, st: st, ws: ws.ID, args: pos,
		svc: auth.NewService(auth.Config{Store: st, WorkspaceID: ws.ID})}
	if err := fn(cmd, f); err != nil {
		fmt.Fprintf(c.stderr, "skirl %s %s: %v\n", group, sub, err)
		if errors.Is(err, errUsage) {
			return 2
		}
		return 1
	}
	return 0
}

// adminFlags holds every admin flag; each command defines the ones it takes.
type adminFlags struct {
	admin, passwordStdin, read, publish bool
	force                               bool
	name, topic, expires, visibility    string
	canCreateTopics                     optBool
	retentionDays                       optInt
	file, title, message, priority      string
}

// adminFlagSet is a command's flag set with the flag every command takes;
// define adds its own.
func adminFlagSet(group, sub string) *flag.FlagSet {
	fs := flag.NewFlagSet(group+" "+sub, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {} // -h prints the command's help (printAdminHelp), errors one line
	fs.String("data-dir", "./data", "data directory")
	return fs
}

func isHelp(arg string) bool { return arg == "-h" || arg == "-help" || arg == "--help" }

func (f *adminFlags) define(fs *flag.FlagSet, group, sub string) {
	switch group + " " + sub {
	case "user add":
		fs.BoolVar(&f.admin, "admin", false, "make the user an admin")
		fs.Var(&f.canCreateTopics, "can-create-topics", `true or false: whether they may create topics (default: as "New people may create topics" in Admin → Settings says)`)
		fs.BoolVar(&f.passwordStdin, "password-stdin", false, "read the password from stdin")
	case "user passwd":
		fs.BoolVar(&f.passwordStdin, "password-stdin", false, "read the password from stdin")
	case "token create":
		fs.StringVar(&f.name, "name", "", "label")
		fs.StringVar(&f.topic, "topic", "", "limit the token to this topic")
		fs.BoolVar(&f.read, "read", false, "allow subscribing")
		fs.BoolVar(&f.publish, "publish", false, "allow publishing")
		fs.StringVar(&f.expires, "expires", "", "lifetime, such as 12 hours or 30 days (default: never)")
	case "topic set":
		fs.StringVar(&f.visibility, "visibility", "", "private, public_read, public_write or public")
		fs.Var(&f.retentionDays, "retention-days", "days to keep messages, 1 to 3650")
	case "template set":
		fs.StringVar(&f.file, "file", "", "a template file (YAML)")
		fs.StringVar(&f.title, "title", "", "a file holding the title template")
		fs.StringVar(&f.message, "message", "", "a file holding the message template")
		fs.StringVar(&f.priority, "priority", "", "a file holding the priority template")
		fs.BoolVar(&f.force, "force", false, "replace a template of yours of that name without asking")
	case "topic grant":
		fs.BoolVar(&f.read, "read", false, "allow subscribing")
		fs.BoolVar(&f.publish, "publish", false, "allow publishing")
	}
}

func flagGiven(fs *flag.FlagSet, name string) bool {
	given := false
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == name })
	return given
}

// parseInterspersed parses flags placed before, between or after the
// positional arguments ("token create ops --name ci" as well as
// "user add --admin ops").
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

var adminCommands = map[string]func(*adminCmd, adminFlags) error{
	"user add":        userAdd,
	"user list":       userList,
	"user passwd":     userPasswd,
	"user disable":    func(a *adminCmd, _ adminFlags) error { return a.setDisabled(true) },
	"user enable":     func(a *adminCmd, _ adminFlags) error { return a.setDisabled(false) },
	"user delete":     userDelete,
	"token create":    tokenCreate,
	"token list":      tokenList,
	"token revoke":    tokenRevoke,
	"topic list":      topicList,
	"topic set":       topicSet,
	"topic grant":     topicGrant,
	"topic revoke":    topicRevoke,
	"template list":   templateList,
	"template show":   templateShow,
	"template set":    templateSet,
	"template delete": templateDelete,
}

func (a *adminCmd) want(n int, names string) error {
	if len(a.args) != n {
		return usageErr("want %s", names)
	}
	return nil
}

func (a *adminCmd) user(name string) (store.User, error) {
	u, err := a.st.UserByName(a.ctx, a.ws, strings.ToLower(name))
	if errors.Is(err, store.ErrNotFound) {
		return store.User{}, fmt.Errorf("no user %q", name)
	}
	return u, err
}

func (a *adminCmd) topic(name string) (store.Topic, error) {
	t, err := a.st.TopicByName(a.ctx, a.ws, name)
	if errors.Is(err, store.ErrNotFound) {
		return store.Topic{}, fmt.Errorf("no topic %q (topics are created by publishing to them)", name)
	}
	return t, err
}

// password reads a new password from stdin or, interactively, twice from
// the terminal.
func (a *adminCmd) password(fromStdin bool) (string, error) {
	if fromStdin {
		line, err := bufio.NewReader(io.LimitReader(a.c.stdin, auth.MaxPasswordLen+3)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	if a.c.readSecret == nil {
		return "", usageErr("stdin is not a terminal; pass --password-stdin")
	}
	fmt.Fprint(a.c.stderr, "Password: ")
	first, err := a.c.readSecret()
	if err != nil {
		return "", err
	}
	fmt.Fprint(a.c.stderr, "Repeat password: ")
	second, err := a.c.readSecret()
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New("the passwords do not match")
	}
	return first, nil
}

func userAdd(a *adminCmd, f adminFlags) error {
	if err := a.want(1, "<username>"); err != nil {
		return err
	}
	if _, err := auth.NormalizeUsername(a.args[0]); err != nil {
		return err
	}
	pw, err := a.password(f.passwordStdin)
	if err != nil {
		return err
	}
	role := store.RoleMember
	if f.admin {
		role = store.RoleAdmin
	}
	canCreate, err := a.newPeopleMayCreateTopics()
	if err != nil {
		return err
	}
	if f.canCreateTopics.set {
		canCreate = f.canCreateTopics.v
	}
	u, err := a.svc.CreateUser(a.ctx, auth.NewUser{Username: a.args[0], Password: pw, Role: role, NoTopicCreation: !canCreate})
	if errors.Is(err, store.ErrConflict) {
		return fmt.Errorf("user %q already exists", strings.ToLower(a.args[0]))
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(a.c.stdout, "user %s added (%s)\n", show(u.Username), show(u.Role))
	return nil
}

// newPeopleMayCreateTopics is the setting "New people may create topics"
// (Admin → Settings), as the web app's Add person applies it: on unless
// an admin turned it off.
func (a *adminCmd) newPeopleMayCreateTopics() (bool, error) {
	rows, err := a.st.Settings(a.ctx, a.ws, "users.")
	if err != nil {
		return false, err
	}
	v, ok := rows[settings.KeyDefaultCanCreate]
	return !ok || v == "true", nil
}

func userList(a *adminCmd, _ adminFlags) error {
	if err := a.want(0, "no arguments"); err != nil {
		return err
	}
	users, err := a.st.ListUsers(a.ctx, a.ws)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(a.c.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "USERNAME\tROLE\tDISPLAY NAME\tCREATES TOPICS\tSTATUS\tCREATED")
	for _, u := range users {
		status := "active"
		if !u.Active() {
			status = "disabled " + day(u.DisabledAt)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", show(u.Username), show(u.Role), dash(u.DisplayName), yesNo(u.CanCreateTopics), status, day(u.CreatedAt))
	}
	return w.Flush()
}

func userPasswd(a *adminCmd, f adminFlags) error {
	if err := a.want(1, "<username>"); err != nil {
		return err
	}
	u, err := a.user(a.args[0])
	if err != nil {
		return err
	}
	pw, err := a.password(f.passwordStdin)
	if err != nil {
		return err
	}
	if err := a.svc.SetPassword(a.ctx, u.ID, pw, ""); err != nil {
		return err
	}
	fmt.Fprintf(a.c.stdout, "password of %s changed; their browser sessions were ended\n", show(u.Username))
	return nil
}

func (a *adminCmd) setDisabled(disabled bool) error {
	if err := a.want(1, "<username>"); err != nil {
		return err
	}
	u, err := a.user(a.args[0])
	if err != nil {
		return err
	}
	if disabled {
		_, err = a.svc.DisableUser(a.ctx, u.ID)
	} else {
		_, err = a.svc.EnableUser(a.ctx, u.ID)
	}
	if errors.Is(err, store.ErrLastAdmin) {
		return fmt.Errorf("%s is the last active admin", show(u.Username))
	}
	if err != nil {
		return err
	}
	state := "enabled"
	if disabled {
		state = "disabled; their sessions were ended and their tokens stop working"
	}
	fmt.Fprintf(a.c.stdout, "user %s %s\n", show(u.Username), state)
	return nil
}

func userDelete(a *adminCmd, _ adminFlags) error {
	if err := a.want(1, "<username>"); err != nil {
		return err
	}
	u, err := a.user(a.args[0])
	if err != nil {
		return err
	}
	err = a.svc.DeleteUser(a.ctx, u.ID)
	if errors.Is(err, store.ErrLastAdmin) {
		return fmt.Errorf("%s is the last active admin", show(u.Username))
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(a.c.stdout, "user %s deleted with their sessions, tokens, devices and topic access; their messages and files stay\n", show(u.Username))
	return nil
}

func day(unix int64) string {
	if unix == 0 {
		return "-"
	}
	return time.Unix(unix, 0).UTC().Format("2006-01-02 15:04Z")
}

// dash is a value as a table shows it: "-" for none, else as show does.
func dash(s string) string {
	if s == "" {
		return "-"
	}
	return show(s)
}

// show is a value from the database (a name, a label, a topic) as a command
// prints it: as it is, or quoted with its control characters escaped, so it
// cannot act on the terminal, break a table's row or reorder the text
// around it (SEC1 XSS5; textsafe.Quote). Every printed value from the
// database goes through it.
func show(s string) string { return textsafe.Quote(s) }

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
