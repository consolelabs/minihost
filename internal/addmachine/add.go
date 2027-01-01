package addmachine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
)

const keygenBin = "/usr/bin/ssh-keygen"

// publicRe is the only text that install.sh gets from outside, so it is held to these signs.
var publicRe = regexp.MustCompile(`^ssh-ed25519 [A-Za-z0-9+/]+=*$`)

// keygen runs ssh-keygen, which reaches no other machine.
func (e *Env) keygen(ctx context.Context, args ...string) (string, error) {
	if err := gate.Cmd(ctx, e.Cfg, e.Run, keygenBin, args...); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, keygenBin, args...)
	cmd.Env = []string{"HOME=" + e.Home, "PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	return string(out), err
}

// key gives the public half of the key for a machine, and makes the key when there is none. It never writes over one.
func (e *Env) key(ctx context.Context, id string) (public string, isNew bool, err error) {
	path := e.keyPath(id)
	switch st, err := os.Lstat(path); {
	case errors.Is(err, os.ErrNotExist):
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), remove(path+".pub")); err != nil {
			return "", false, err
		}
		if _, err := e.keygen(ctx, "-q", "-t", "ed25519", "-N", "", "-C", "minihost", "-f", path); err != nil {
			return "", false, errors.New("ssh-keygen could not make the key " + path)
		}
		isNew = true
	case err != nil:
		return "", false, err
	case !st.Mode().IsRegular():
		return "", false, errors.New(path + " is no plain file, so it stays as it is")
	default:
		if err := os.Chmod(path, 0o600); err != nil {
			return "", false, err
		}
	}
	text, err := e.keygen(ctx, "-y", "-P", "", "-f", path)
	if words := strings.Fields(text); err == nil && len(words) >= 2 {
		public = words[0] + " " + words[1]
	}
	if !publicRe.MatchString(public) {
		return "", isNew, errors.New(path + " is no key that Mini Host made. Move it away, then run this again")
	}
	return public, isNew, nil
}

// newID is a name for the files of a new machine that no other machine of the list has.
func (e *Env) newID(a address) string {
	id := a.id()
	for n := 2; ; n++ {
		if _, err := os.Lstat(filepath.Join(e.dir(), id+".json")); err != nil {
			return id
		}
		id = fmt.Sprintf("%s-%d", a.id(), n)
	}
}

// Add is `minihost add noa@kitchen-mac`, for a person in Terminal. It gives the exit code: 0 done, 2 wrong words, 3 refused, 4 it did not work.
// Every step can be done again, so a second run repairs the first one.
func (e *Env) Add(ctx context.Context, target, name string, out, screen io.Writer) int {
	say := func(format string, words ...any) { fmt.Fprintf(out, format+"\n", words...) }
	a, err := parseTarget(target)
	if err != nil {
		say("%s", err)
		return 2
	}
	if utf8.RuneCountInString(name) > 60 || config.Hidden(name) {
		say("The name has to be plain text with 60 signs at most.")
		return 2
	}
	m := e.at(a)
	if m != nil && m.User != a.User {
		say("%s is in the list already, as %s. To change the user, run first: minihost add forget %s", m.Name, m.address, m.ID)
		return 3
	}
	isSaved := m != nil
	if !isSaved {
		m = &saved{ID: e.newID(a), Name: a.label(), address: a, State: "unread"}
	}
	m.Name = cmp.Or(name, m.Name)
	stop := func(state string) int {
		say("%s", e.text(m, state))
		if state == Barred {
			return 3
		}
		return 4
	}

	ips, err := e.findAddresses(ctx, m.ID, a)
	if err != nil {
		return stop(err.Error())
	}
	if err := os.MkdirAll(e.dir(), 0o700); err != nil {
		say("%s", err)
		return 4
	}

	public, isNew, err := e.key(ctx, m.ID)
	if err != nil {
		say("%s", err)
		return 4
	}
	say("1 of 4  The key on this Mac: ~/.ssh/minihost_%s, %s.", m.ID, map[bool]string{true: "new", false: "it was there already"}[isNew])
	say("2 of 4  Connecting to %s. ssh can ask if you know this machine, and for the password of %s there. Mini Host does not see the password.", a, a.User)
	var res result
	for _, ip := range ips {
		if res = e.install(ctx, m.ID, a, ip, public, screen); strings.Contains(res.out, "minihost ") || sshFailure(res.err) != NoAnswer {
			break
		}
	}
	told := map[string]string{}
	for _, line := range strings.Split(res.out, "\n") {
		if words := strings.Fields(line); len(words) >= 2 && words[0] == "minihost" {
			told[words[1]] = strings.Join(words[2:], " ")
		}
	}
	if _, isDone := told["done"]; !isDone {
		// Nothing was put there with this key, so the new key goes too. From the word kind on something can be there, and the next run needs the same key.
		if isNew && told["kind"] == "" {
			if err := e.deleteKey(m.ID); err != nil {
				say("%s", err)
			}
		}
		switch {
		case told["stop"] == "kind":
			say("%s is no Mac and no Linux machine. Mini Host has no script for it, and nothing was changed there.", m.Name)
		case told["stop"] == "link":
			say("On %s ~/.minihost or ~/.ssh/authorized_keys is a link to another place. Mini Host does not write through it, and nothing was changed there.", m.Name)
		case ctx.Err() != nil:
			say("Stopped. To go on, run the same command again.")
		case told["kind"] != "":
			say("%s did not take everything: its disk can be full, or a file is locked. Run the same command again.", m.Name)
		case sshFailure(res.err) == Refused:
			say("%s did not let %s in. Nothing was changed there. ssh asks with your usual keys and the password, not with the settings in ~/.ssh/config.", m.Name, a.User)
		case strings.Contains(res.err, "HAS CHANGED"):
			return stop(HostChanged)
		case sshFailure(res.err) == HostChanged:
			say("You did not accept the machine, so nothing was changed there.")
		case res.code >= 0 && res.code != 255:
			say("%s let you in, but it did not run the setup. Nothing was put there.", m.Name)
		default:
			return stop(sshFailure(res.err))
		}
		return 4
	}
	say("3 of 4  %s is %s. The script is there: ~/.minihost/look.sh", m.Name, kindWord(told["kind"]))
	say("        Its line in ~/.ssh/authorized_keys %s.", map[string]string{"added": "is new", "repaired": "was wrong and is right now", "same": "was right already"}[told["line"]])
	if told["others"] != "0" {
		say("        There is another line of Mini Host with another key. It belongs to another Mac, or to a key that is gone. It stays as it is.")
	}

	undo := e.undo(m)
	state, kind, answer := e.try(ctx, m)
	if state != Ready {
		say("4 of 4  The check did not work.")
		if isSaved {
			m.took(state, kind, answer, e.stamp())
			if err := e.saveAnswer(m); err != nil {
				say("%s", err)
			}
		}
		say("%s", undo)
		return stop(state)
	}
	m.took(state, kind, answer, e.stamp())
	if err := e.locked(func() error { return e.save(m) }); err != nil {
		say("The machine could not be saved: %s", err)
		return 4
	}
	say("4 of 4  %s", e.text(m, Ready))
	say("To undo it: minihost add forget %s. %s", m.ID, undo)
	return 0
}

// try reads a machine once with our key. When the machine does not hold the key to the script, our half is deleted at once.
func (e *Env) try(ctx context.Context, m *saved) (state, kind string, answer *Answer) {
	e.barred() // once for all machines, and not from the time of one: Tailscale can be slow
	ctx, cancel := context.WithTimeout(ctx, e.readLimit)
	defer cancel()
	ips, err := e.findAddresses(ctx, m.ID, m.address)
	if err != nil {
		return err.Error(), "", nil
	}
	if !e.hasKey(m.ID) {
		return NoKey, "", nil
	}
	body := ""
	for _, ip := range ips {
		res, mark := e.read(ctx, m.ID, m.address, ip)
		if state, kind, body = judge(res, mark); state != NoAnswer {
			break
		}
	}
	switch state {
	case NotHeld:
		if e.deleteKey(m.ID) != nil {
			state = Refused // the text of not_held says that the key is gone
		}
	case Ready, ScriptOld:
		if answer = parse(kind, body); answer == nil {
			return BadAnswer, kind, nil
		}
		if state == ScriptOld {
			answer.Gaps = append(answer.Gaps, Gap{What: "What a newer script reads", Why: "The script there is from an older Mini Host. It still works."})
		}
	}
	return state, kind, answer
}

// took moves the machine as sm-node says. The last answer stays when a read fails, but for a machine that is barred now.
func (m *saved) took(state, kind string, answer *Answer, now string) {
	m.ReadAt = now
	switch state {
	case Ready, ScriptOld:
		m.State, m.Reason, m.AsOf, m.Kind, m.Answer = "up", "", now, kind, answer
	case NoAnswer, NoName:
		if m.State != "refused" { // a refusal stays until a good read
			m.State, m.Reason = "old", NoAnswer
		}
	case NoKey:
		m.State = "refused"
		if m.Reason != NotHeld { // then we deleted the key
			m.Reason = Refused
		}
	case Barred:
		m.State, m.Reason, m.AsOf, m.Answer = "refused", Barred, "", nil
	default:
		m.State, m.Reason = "refused", state
	}
}

// Checked is the answer of `minihost add check`.
type Checked struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	Target        string `json:"target"`
	State         string `json:"state"`
	Kind          string `json:"kind"`
	Name          string `json:"name"`
	Text          string `json:"text"`
	Undo          string `json:"undo"`
}

// Check reads one machine, by its id or as user@host. A machine that `add` could not finish is saved when the check is good.
func (e *Env) Check(ctx context.Context, which string) (Checked, error) {
	m := e.load(which)
	if m == nil && strings.Contains(which, "@") {
		a, err := parseTarget(which)
		if err != nil {
			return Checked{}, err
		}
		if m = e.at(a); m == nil || m.User != a.User {
			m = &saved{ID: e.newID(a), Name: a.label(), address: a, State: "unread"}
		}
	}
	if m == nil {
		return Checked{SchemaVersion: schemaVersion, ID: which, State: NoKey, Name: which, Text: "No machine with the id " + which + " is in the list."}, nil
	}
	undo := e.undo(m)
	state, kind, answer := e.try(ctx, m)
	m.took(state, kind, answer, e.stamp())
	err := e.saveAnswer(m)
	if state == Ready && e.load(m.ID) == nil {
		err = e.locked(func() error { return e.save(m) })
	}
	c := Checked{SchemaVersion: schemaVersion, ID: m.ID, Target: m.address.String(), State: state, Kind: m.Kind, Name: m.Name, Text: e.text(m, state)}
	if state == BadAnswer { // the list of states has no word for it
		c.State = NoAnswer
	}
	if state == NotHeld || state == NoKey && m.Reason == NotHeld {
		c.Undo = undo
	}
	return c, err
}

// Forgotten is the answer of `minihost add forget`.
type Forgotten struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	State         string `json:"state"`
	Undo          string `json:"undo"`
}

// Forget deletes our key, the machine and its host key from this Mac. It connects to nobody: the key there can only read.
func (e *Env) Forget(id string) (Forgotten, error) {
	f := Forgotten{SchemaVersion: schemaVersion, ID: id, State: "unknown"}
	if !config.ValidFleetID(id) {
		return f, nil
	}
	file := filepath.Join(e.dir(), id+".json")
	if _, err := os.Lstat(file); err != nil && !e.hasKey(id) {
		return f, nil
	}
	m := e.load(id)
	if m == nil {
		m = &saved{ID: id, Name: "the other machine"}
	}
	f.State, f.Undo = "forgotten", e.undo(m)
	return f, e.locked(func() error {
		return errors.Join(e.deleteKey(id), remove(file, e.hostsPath(id), e.hostsPath(id)+".old"))
	})
}

// undo says what to delete on the other machine. Ask it before the key is deleted: the end of the public half names the line.
func (e *Env) undo(m *saved) string {
	end := "minihost"
	b, _ := os.ReadFile(e.keyPath(m.ID) + ".pub")
	if words := strings.Fields(string(b)); len(words) >= 2 && publicRe.MatchString(words[0]+" "+words[1]) {
		end = words[1][len(words[1])-8:] + " minihost"
	}
	return fmt.Sprintf("On %s delete the folder ~/.minihost, and in ~/.ssh/authorized_keys the line that ends with: %s", m.Name, end)
}

func kindWord(kind string) string {
	return map[string]string{"mac": "a Mac", "linux": "a Linux machine"}[kind]
}

// text is one plain sentence for a state, or two.
func (e *Env) text(m *saved, state string) string {
	again := "Run this in Terminal: minihost add " + m.address.String()
	switch state {
	case Ready:
		return m.Name + " can be read. The key can run the script there and nothing else: Mini Host just tried."
	case NoKey:
		return "This Mac has no key for " + m.Name + " yet. " + again
	case NoName:
		return "No machine has the name " + m.Host + "."
	case NoAnswer:
		return m.Name + " does not answer. It may sleep, or SSH is off there."
	case Refused:
		return m.Name + " does not know the key of Mini Host. " + again
	case HostChanged:
		return m.Name + " shows another host key than the first time. If you set it up again, run: minihost add forget " + m.ID + ", then add it again. If not, somebody else may answer in its place."
	case ScriptGone:
		return "The script on " + m.Name + " is gone. " + again
	case ScriptChanged:
		return "The script on " + m.Name + " was changed, so nothing is read with it. " + again
	case ScriptOld:
		return "The script on " + m.Name + " is from an older Mini Host. It still works. " + again
	case NotHeld:
		return m.Name + " does not hold the key to the script: it ran another command. Mini Host deleted its half of the key."
	case Barred:
		if e.Cfg == nil || e.Cfg.HostTools == nil && !e.Cfg.NoSettings {
			return "Nothing was asked: your settings have no " + config.HostToolsFile + ", so nobody knows which machines Mini Host must never connect to."
		}
		return "Your settings say that Mini Host must never connect to this machine, or it leads to one of those."
	}
	return "The answer of " + m.Name + " came only in part."
}

// code is the exit code for a state: 0 good, 1 it needs a look, 3 refused by the settings.
func code(state string, good ...string) int {
	switch {
	case slices.Contains(good, state):
		return 0
	case state == Barred:
		return 3
	}
	return 1
}

// Code is the exit code of `add check`.
func (c Checked) Code() int { return code(c.State, Ready) }
