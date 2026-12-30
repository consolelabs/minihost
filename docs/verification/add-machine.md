# Verification: `minihost add` and `minihost added`

This Mac reads another machine over SSH, with a key that can run one reading script and nothing else.

```
Command: go test -race -count=1 ./internal/addmachine ./cmd/minihost ./internal/gate ./internal/testenv
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/addmachine	22.161s
ok  	github.com/consolelabs/minihost/cmd/minihost	23.825s
ok  	github.com/consolelabs/minihost/internal/gate	4.168s
ok  	github.com/consolelabs/minihost/internal/testenv	1.421s
Verdict: PASS
```

## Against a real SSH server

The tests in `server_test.go` start `/usr/sbin/sshd` as the user who runs them, on 127.0.0.1 with a free port. Its host key, settings, `authorized_keys` and home are in a temp folder. sshd starts each login in the home folder that the system knows, so the test sends it to the temp home, and first asks with a harmless command where it landed. When that is another place the test is skipped before anything of Mini Host runs there.

- `add` puts the script and one line there, and a second run leaves the file byte for byte as it was.
- The key asks for another command and gets only the script.
- A line without `command=` is `not_held`, and our half of the key is deleted. `added` finds it too.
- A changed script, a script that is gone, a line that is gone and another host key each have their own word, and the last answer stays.
- In a terminal ssh asks about the host key. "no" puts nothing there and leaves no key, "yes" goes on.
- The words that a program was started with, and those in a job file, are not in the answer.

## The negative control

Each change below was made in a copy of the repo, and the tests named went red.

```
Command: go test ./internal/addmachine, with one guard taken out at a time
Exit: 1
Output:
the answer of another command counts as good: FAIL TestJudge, TestWhatIsWrongThere
the line has no command=: FAIL TestTheLineInAuthorizedKeys, TestAddOnARealServer
a wrong line is kept and a new one is added: FAIL TestTheLineInAuthorizedKeys
a script with another sum counts as good: FAIL TestJudge, TestWhatIsWrongThere
a name that leads to a barred address passes: FAIL TestTheSettingsAreAskedFirst
the host key is asked for and not held: FAIL TestTheWordsForSSH
the key stays after not_held: FAIL TestAReadFindsAKeyThatIsNotHeld
Verdict: RED
```

## Not tried

- A real Linux machine. The script for Linux ran in `sh` and `dash` on a Mac, with made-up programs and a made-up `/proc`.
- A password. No test has one: ssh asks for it itself, in the same terminal as for the host key.
- A second real machine, a name that Bonjour finds, and a Mac on which nobody is logged in.
