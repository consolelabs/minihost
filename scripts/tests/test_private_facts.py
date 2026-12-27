#!/usr/bin/env python3
"""Self-test of private-facts. Bad lines are put together here, so that this file is clean itself. The own words are made up."""
import os
import shutil
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "private-facts"
ENV = {k: v for k, v in os.environ.items() if not k.startswith("GIT_") and k != "PRIVATE_WORDS"}
BAD = {
    "address": ["ip 100." + "64.0.1", "(100." + "127.9.9)", "10." + "0.0.1", "http://10." + "255.3.4:80", "ssh:10." + "1.2.3", "172." + "16.0.1",
                "172." + "31.9.9", "192." + "168.7.1", "192." + "168.7.0/24", "10." + "0.0.0/80", "10." + "0.0.0", "100." + "64.0.0/11", "fd7a:" + "115c:a1e0::9", "fd12:" + "3456:789a::1", "[fc00:" + "1234:5678::9]:80", "fd00:" + ":5", "_fd12:" + "3456::1", "FD7A:" + "115C:A1E0:ab12::/64"],
    "secret": ["op:/" + "/Vault/x/y", "OP:/" + "/Vault/x/y", "op:/" + "/Example2/x", "op:\\/" + "\\/Vault", "op%3A%2F" + "%2FVault"],
    "home": ["/Users" + "/zed/x", "/users" + "/Zed", "/Users" + "/noah", "/Volumes/a/Users" + "/zed", "\\/Users" + "\\/bob", "%2FUsers" + "%2Fbob", "/Users" + "/me", "/Users" + "/me/x", "/Users" + "/runner", "home=/Users" + "/runner\"", "\\u002fUsers" + "\\u002fbob"],
    "label": ["com." + "acme.sync", '"label": "zed' + '.sync"', "zed" + ".photos.plist", "<key>Label</key>\n<string>zed" + ".sync</string>",
              "gui/501/zed" + ".sync", "system/zed" + ".sync", '"\\tcom.' + 'acme.sync"', '{\\"label\\":\\"zed' + '.sync\\"}'],
    "host": ["nas.tail0abc" + ".ts.net", "NAS.TAIL0ABC" + ".TS.NET", "box.fluffy-otter" + ".ts.net", "_k.tail9ab" + ".ts.net_", "k.tail9ab" + ".ts.net.md", "_nas" + ".local_", "nas" + ".lan", "box" + ".local", "NAS" + ".HOME.ARPA", "ssh://nas" + ".local:22", "attic" + ".lan", "box" + ".local.", "x.mail" + ".local", "nas\\u002e" + "local"],  # private-data: allow made-up lines
    "mail": ["jane.doe@realbox" + ".local", "jane.doe@noa-mini" + ".local", "jane@mail.corp" + ".local"],  # private-data: allow made-up lines
    "words": ["Quillfeather", "myQuillfeatherJob", "QUILLFEATHER", "garden_club", "Garden Club", "GardenClub", "// the garden\n// club", "quill-\n  feather",
              "a zed b", "Zed's", "zed_x", '"\\tzed"', '"\\nZed"', "\\u003czed", "%2Fzed", "\\bzed\\b", "x\\tquillfeather", "10." + "98.0.7"],
}
GOOD = ["192.0" + ".2.7", "100.200" + ".1.1", "100.63" + ".1.1", "1100.64" + ".1.1", "op://" + "Example/x/y", "op://<vault>/x", "/Users/noa", "/Users/noa/Pictures", "/Users/noa.", "noa-home.ts.net", "a.home-example.ts.net", "noa-mini.local", "noas-air.lan", "noa@garage-box.local", "Studio-mini.local", "time.Local", "config.local", "Calendar.local", "_http._tcp.local", "host.lan_ip", "config.local.toml",  # private-data: allow made-up lines
        "x.2026-12-21-195500.local", "fc00::/7", "fd00::/8", "add:fd", "cafd:12::", "/Users/runner/w", "com.noa.photos.import", '"label": "com.example.sync"', "so.console.minihost.plist", "window.location.href", "dazed", "zedx", "10.98.0", "Info.plist",  # private-data: allow made-up lines
        "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "fd7a:115c:a1e0::/48", "198.51.100.7", "203.0.113.9", "2001:db8::1", "10.2.1", "v10.2.1-rc", "172.15.0.1", "172.32.0.1", "192.169.1.1", "110.1.1.1", "system/com.apple.x", "docs/system/a", "100%", "\\/Users\\/noa", "\\tdazed"]  # private-data: allow made-up lines


class PrivateFacts(unittest.TestCase):
    def setUp(self):
        tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, tmp)
        self.root, self.words = tmp / "product", tmp / "words.txt"
        (self.root / "scripts").mkdir(parents=True)
        shutil.copy(SCRIPT, self.root / "scripts")
        self.todo = self.root / "scripts" / "private-facts.todo"
        self.words.write_text("# made up\nquillfeather\ngarden club\nzed  # short\n10.98.0.\n")

    def put(self, name, text):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(text if isinstance(text, bytes) else text.encode())

    def run_it(self, *args, code):
        args = args or ("--words", str(self.words))
        run = subprocess.run([sys.executable, str(self.root / "scripts" / "private-facts"), *args], capture_output=True, text=True, env=ENV)
        self.assertEqual(run.returncode, code, run.stdout + run.stderr)
        return run.stdout + run.stderr

    def test_each_rule_finds_its_bad_lines_and_never_shows_the_word(self):
        for rule, lines in BAD.items():
            for line in lines:
                with self.subTest(rule=rule, line=line):
                    self.put("a.txt", "one\n" + line)
                    out = self.run_it(code=1)
                    self.assertIn(f": {rule}\n", out)
                    self.assertRegex(out, r"a\.txt:[23]: ")
                    self.assertNotIn(line.lower(), out.lower())

    def test_near_misses_pass(self):
        self.put("examples/a.txt", "\n".join(GOOD))
        self.run_it(code=0)
        self.put("examples/a.txt", BAD["secret"][0])
        self.assertIn("examples/a.txt:1: secret", self.run_it(code=1))

    def test_other_encodings_and_file_names(self):
        for data in ("é\nQuillfeather".encode("latin-1"), "\nQuillfeather".encode("utf-16")):
            self.put("a.txt", data)
            self.assertIn("a.txt:2: words", self.run_it(code=1))
        self.put("garden-club.png", b"\x89PNG")
        self.assertIn("garden-club.png:0: words", self.run_it(code=1))

    def test_the_data_of_a_font_is_noise_and_nothing_else_is(self):
        for kind in ("font/woff2", "font/ttf;charset=utf-8", "application/font-woff", "application/x-font-ttf"):
            font = f"src:url(data:{kind};base64,d09GMg+zed/Quillfeather9Zed==)"
            for text, code in ((font, 0), (font + " zed", 1), ("Quillfeather " + font, 1), (font.replace("==", "==Quillfeather"), 1), (font + "\n" + font + "\nzed", 1)):
                with self.subTest(kind=kind, text=text):
                    self.put("a.css", text)
                    self.assertIn("ok" if code == 0 else f"a.css:{text.count(chr(10)) + 1}: words", self.run_it(code=code))
        for other in ("data:image/png;base64,", "data:image/svg+xml;base64,", "data:text/plain;base64,", "data:application/json;base64,", "data:font/woff2,", "font/woff2;base64,"):
            with self.subTest(other=other):
                self.put("a.css", f"url({other}AA+Quillfeather9)")
                self.assertIn("a.css:1: words", self.run_it(code=1))
        self.put("a.css", "url(data:font/woff2;base64,AA/Users" + "/zedd)")
        self.assertIn("a.css:1: home", self.run_it(code=1))

    def test_the_list_of_words(self):
        self.put("a.txt", "Quillfeather")
        self.put("words.txt", "one")
        self.assertEqual(subprocess.run([sys.executable, str(self.root / "scripts" / "private-facts")], env={**ENV, "PRIVATE_WORDS": "quillfeather"}, capture_output=True).returncode, 1)
        self.words.write_text("\ufeffquillfeather\n", encoding="utf-8")
        self.assertIn("a.txt:1: words", self.run_it(code=1))
        for args in (["--words", "quillfeather\nzed"], ["--words", "quillfeather" * 999], ["quillfeather\nzed"], ["--shapes-only=quillfeather"]):
            self.assertNotIn("quillfeather", self.run_it(*args, code=2))
        self.words.write_text("# nothing\n\n")
        for args in ([], ["--words", "/no/such/file"], ["--write"], ["--shapes-only", "--write"], ["--words", str(self.root / "words.txt")]):
            self.run_it(*args, code=2)
        self.run_it("--shapes-only", code=0)

    def test_the_todo_list_only_gets_shorter(self):
        write = ("--words", str(self.words), "--write")
        self.put("a.txt", "zed zed")
        self.put("b.txt", "zed")
        self.run_it(*write, code=0)
        self.run_it(code=0)
        self.run_it("--shapes-only", code=0)
        for name, text in (("a.txt", "zed zed zed"), ("a.txt", "zed /Users" + "/x"), ("c.txt", "zed")):
            rows = self.todo.read_text()
            self.put(name, text)
            self.assertIn(f"{name}:1: ", self.run_it(code=1))
            self.run_it(*write, code=1)
            self.assertEqual(self.todo.read_text(), rows)
            self.put(name, "zed zed" if name == "a.txt" else "")
        (self.root / "b.txt").rename(self.root / "scripts" / "b.txt")
        self.run_it(code=1)
        self.run_it(*write, code=0)
        self.put("a.txt", "clean")
        self.assertIn("a.txt: clean or gone", self.run_it(code=1))
        self.run_it(*write, code=0)
        self.assertEqual(self.todo.read_text().splitlines()[1:], ["scripts/b.txt\twords=1"])

    def test_new_and_changed_pictures_are_named_and_change_no_exit_code(self):
        git = lambda *args: subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", *args], cwd=self.root, env=ENV, check=True, capture_output=True)
        for name in ("same.png", "changed.png", "moved.png"):
            self.put(name, name)
        for args in (("init", "-q"), ("add", "-A"), ("commit", "-qm", "base"), ("update-ref", "refs/remotes/origin/main", "HEAD"), ("mv", "moved.png", "there.png")):
            git(*args)
        self.put("changed.png", "other")
        self.put("new.JPG", "x")
        self.assertEqual([row for row in self.run_it(code=0).splitlines() if "Picture" in row], ["Picture to look at: changed.png", "Picture to look at: new.JPG"])


    def test_a_mark_with_a_reason_lets_a_form_pass_and_no_word(self):
        line, mark = BAD["secret"][0], " // private-data: " + "allow"
        for text, code in ((line + mark + " made up", 0), (line + mark, 1), (line + mark + " \n", 1), (line + "\n" + mark + " made up", 1), ("zed" + mark + " made up", 1)):
            with self.subTest(text=text):
                self.put("a.txt", text)
                self.run_it(code=code)

    def test_a_picture_name_hides_no_text(self):
        for name in ("leak.pdf", "x.gif", "x.PNG"):
            for line in (BAD["secret"][0], BAD["address"][0], "zed"):
                with self.subTest(name=name, line=line):
                    self.put(name, "one\n" + line)
                    self.assertIn(f"{name}:2: ", self.run_it(code=1))
            self.put(name, b"\x89PNG\r\n\x1a\n\0\0\0\rIHDR zed quillfeather")  # a short word in the data of a picture is noise
            self.run_it(code=0)
            self.put(name, b"\0 " + BAD["address"][0].encode())
            self.assertIn(f"{name}:1: address", self.run_it(code=1))
            (self.root / name).unlink()

    def test_the_list_itself_is_read(self):
        self.put("a.txt", BAD["secret"][0])
        self.put("scripts/private-facts.todo", "a.txt\tsecret=1\n")
        self.run_it("--shapes-only", code=0)
        for line in ("# " + BAD["address"][0], BAD["address"][0] + "\taddress=1"):
            with self.subTest(line=line):
                self.put("scripts/private-facts.todo", "a.txt\tsecret=1\n" + line + "\n")
                self.assertIn("private-facts.todo:2: address", self.run_it("--shapes-only", code=1))

    def base(self, change=None, rows="a.txt\tsecret=2\n"):
        """A base with a list, and a head that is a copy of it with a change."""
        head = self.root.parent / "head"
        shutil.rmtree(head, ignore_errors=True)
        self.put("a.txt", (BAD["secret"][0] + "\n") * 2)
        self.put("scripts/private-facts.todo", rows)
        shutil.copytree(self.root, head)
        for name, text in (change or {}).items():
            if text is None:
                (head / name).unlink()
            else:
                (head / name).parent.mkdir(exist_ok=True, parents=True)
                (head / name).write_text(text)
        return "--shapes-only", "--tree", str(head)

    def test_base_mode_takes_a_cleaner_file(self):
        self.assertIn("ok", self.run_it(*self.base(), code=0))
        for change in ({"a.txt": BAD["secret"][0]}, {"a.txt": "clean"}, {"a.txt": None}, {"a.txt": "clean", "scripts/private-facts.todo": "# none\n"}):
            with self.subTest(change=change):
                self.assertIn("ok", self.run_it(*self.base(change), code=0))
        marked = self.run_it(*self.base({"b.txt": "one\n" + BAD["secret"][0] + " # private-data: " + "allow made up"}), code=0)
        self.assertIn("note  b.txt:2: allowed by a mark\n", marked)
        self.assertIn("note  a.txt", self.run_it(*self.base({"a.txt": "clean"}), code=0))

    def test_base_mode_cannot_be_switched_off_by_the_head(self):
        leak, todo, script = BAD["secret"][0], "scripts/private-facts.todo", "scripts/private-facts"
        for change, says in (
            ({"b.txt": leak}, "b.txt:1: secret"),
            ({"a.txt": (leak + "\n") * 3}, "a.txt:3: secret"),
            ({"b.txt": leak, todo: "a.txt\tsecret=2\nb.txt\tsecret=1\n"}, "b.txt:1: secret"),
            ({todo: "a.txt\tsecret=3\n"}, "the list is longer"),
            ({todo: "a.txt\tsecret=2\nb.txt\tsecret=1\n"}, "the list is longer"),
            ({todo: "a.txt\tsecret=many\n"}, "cannot read the list"),
            ({script: "import sys; sys.exit(0)\n", "b.txt": leak}, "b.txt:1: secret"),
            ({todo: "# none\n"}, "a.txt:1: secret"),
            ({todo: "a.txt\tsecret=1\n"}, "the list allows 1"),
            ({script: None}, "is gone"),
            ({script: None, "scripts/other": "x"}, "is gone"),
            ({todo: None}, "is gone"),
        ):
            with self.subTest(says=says, change=list(change)):
                self.assertIn(says, self.run_it(*self.base(change), code=1))

    def test_base_mode_prints_no_command_for_the_runner(self):
        out = self.run_it(*self.base({"x\n::add-mask::y": BAD["secret"][0], "##[stop-commands]x": BAD["secret"][0]}), code=1)
        self.assertNotIn("::add", out)
        self.assertNotIn("##[", out)

    def test_a_new_line_in_a_name_moves_no_mark(self):
        self.put("x\ny", "one\n" + BAD["secret"][0] + "\n# private-data: " + "allow made up")
        self.assertIn("x?y:2: secret", self.run_it(code=1))

    def test_an_address_in_a_file_name(self):
        self.put("fd12:" + "3456::1.txt", "clean")
        self.assertIn("fd12:3456?1.txt:0: address", self.run_it("--shapes-only", code=1))

    def test_many_underscores_are_not_slow(self):
        self.put("a.txt", "a_" * 40000 + "\nx.local.toml x.lan.toml x.ts.netx")
        start = time.monotonic()
        self.run_it("--shapes-only", code=0)
        self.assertLess(time.monotonic() - start, 3)  # 0.3 s here, 10 s before
        self.put("a.txt", "a_" * 400 + "nas" + ".local")
        self.assertIn("a.txt:1: host", self.run_it("--shapes-only", code=1))

    def test_base_mode_does_not_call_a_file_with_own_words_clean(self):
        args = self.base(rows="a.txt\tsecret=2\nw.txt\twords=1\n")
        for text, note in (("zed", None), ("zed too", "note  w.txt: on the list, and its text")):
            self.put("w.txt", "zed")
            (Path(args[-1]) / "w.txt").write_text(text)
            out = self.run_it(*args, code=0)
            self.assertNotIn("clean or gone", out)
            self.assertIn(note, out) if note else self.assertNotIn("w.txt", out)

    def test_base_mode_takes_no_folder_that_is_a_link(self):
        args = self.base()
        head = Path(args[-1])
        (head / "scripts").rename(head / "s2")
        for to in ("s2", str(self.root / "scripts")):
            (head / "scripts").unlink(missing_ok=True)
            (head / "scripts").symlink_to(to)
            self.assertIn("is gone", self.run_it(*args, code=1))

    def test_a_folder_that_looks_like_a_git_repo_runs_nothing(self):
        """Git takes a folder with these files as a repo and reads its config, which can name a program."""
        bare = {"leak.md": BAD["secret"][0], "HEAD": "ref: refs/heads/main\n", "refs/x": "", "objects/x": "", "info/exclude": "leak.md\n",
                "config": "[core]\n\trepositoryformatversion = 0\n\tbare = false\n\tworktree = .\n\tfsmonitor = \"touch ran; false\"\n"}
        self.assertIn("looks like a bare repo", self.run_it(*self.base(bare), code=2))
        for name, text in bare.items():
            self.put(name, text)
        self.assertIn("leak.md:1: secret", self.run_it("--shapes-only", code=1))
        self.assertEqual(list(self.root.parent.rglob("ran")), [])

    def test_base_mode_names_a_listed_file_with_a_new_text(self):
        other = "op:/" + "/Other/x\n"
        self.assertNotIn("a.txt", self.run_it(*self.base(), code=0))
        self.assertIn("note  a.txt: on the list, and its text is not the one of the base", self.run_it(*self.base({"a.txt": other * 2}), code=0))
        self.assertIn("z/a.txt:1: secret", self.run_it(*self.base({"a.txt": None, "z/a.txt": other}), code=1))

    def test_base_mode_is_no_way_to_write(self):
        for args in (("--tree", str(self.root), "--write", "--words", str(self.words)), ("--tree", "/no/such/folder", "--shapes-only")):
            self.run_it(*args, code=2)


if __name__ == "__main__":
    unittest.main()
