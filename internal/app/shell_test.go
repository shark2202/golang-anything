package app

import (
	"path/filepath"
	"runtime"
	"testing"
)

func shellTexts(command string, unix bool) []string {
	words := shellWordsAs(command, unix)
	texts := make([]string, 0, len(words))
	for _, word := range words {
		texts = append(texts, word.text)
	}
	return texts
}

func shellOps(command string, unix bool) [][2]interface{} {
	var out [][2]interface{}
	for _, word := range shellWordsAs(command, unix) {
		out = append(out, [2]interface{}{word.text, word.op})
	}
	return out
}

func TestShellWordsReadShSyntax(t *testing.T) {
	if got := shellTexts("python3 \\\nreset.py", true); !equalStrings(got, []string{"python3", "reset.py"}) {
		t.Fatalf("continuation = %q", got)
	}
	if got := shellTexts("python3 \\\n  reset.py", true); !equalStrings(got, []string{"python3", "reset.py"}) {
		t.Fatalf("continuation with spaces = %q", got)
	}
	if got := shellTexts("echo '' x", true); !equalStrings(got, []string{"echo", "", "x"}) {
		t.Fatalf("empty quotes = %q", got)
	}
	ops := shellOps("echo result > \\\n snapshot.sql", true)
	want := [][2]interface{}{
		{"echo", false}, {"result", false}, {">", true}, {"snapshot.sql", false},
	}
	if len(ops) != len(want) {
		t.Fatalf("ops = %v", ops)
	}
	for i := range want {
		if ops[i] != want[i] {
			t.Fatalf("ops = %v", ops)
		}
	}
	if got := shellTexts("python3 re\\\nset.py", true); !equalStrings(got, []string{"python3", "reset.py"}) {
		t.Fatalf("escaped newline = %q", got)
	}
	if got := shellTexts("python3 \"re\\\nset.py\"", true); !equalStrings(got, []string{"python3", "reset.py"}) {
		t.Fatalf("quoted continuation = %q", got)
	}
	if got := shellTexts("(python3 reset.py)", true); !equalStrings(got, []string{"python3", "reset.py"}) {
		t.Fatalf("parentheses = %q", got)
	}
	if got := shellTexts("python3 '(x).py'", true); !equalStrings(got, []string{"python3", "(x).py"}) {
		t.Fatalf("quoted parentheses = %q", got)
	}
	if got := shellTexts(`echo "a\"b" "c\d"`, true); !equalStrings(got, []string{"echo", `a"b`, `c\d`}) {
		t.Fatalf("double quotes = %q", got)
	}
	if got := shellTexts(`echo 'a\b'`, true); !equalStrings(got, []string{"echo", `a\b`}) {
		t.Fatalf("single quotes = %q", got)
	}
}

func TestShellWordsReadCmdSyntax(t *testing.T) {
	if got := shellTexts("if exist app.db (python reset.py)", false); !equalStrings(got, []string{"if", "exist", "app.db", "python", "reset.py"}) {
		t.Fatalf("cmd block = %q", got)
	}
	if got := shellTexts("(python reset.py)", false); !equalStrings(got, []string{"python", "reset.py"}) {
		t.Fatalf("cmd parentheses = %q", got)
	}
	if got := shellTexts("python my(1).py", false); !equalStrings(got, []string{"python", "my(1).py"}) {
		t.Fatalf("cmd name parentheses = %q", got)
	}
	if got := shellTexts(`python "a (1).py"`, false); !equalStrings(got, []string{"python", "a (1).py"}) {
		t.Fatalf("cmd quoted parentheses = %q", got)
	}
	if got := shellTexts("(echo ^(x^))", false); !equalStrings(got, []string{"echo", "(x)"}) {
		t.Fatalf("cmd carets = %q", got)
	}
}

func TestShellWordsSkipShComments(t *testing.T) {
	if got := shellTexts("# <<EOF\npython3 reset.py", true); !equalStrings(got, []string{"python3", "reset.py"}) {
		t.Fatalf("comment = %q", got)
	}
	if got := shellTexts("python3 reset.py # then <<EOF\necho ok", true); !equalStrings(got, []string{"python3", "reset.py", "echo", "ok"}) {
		t.Fatalf("trailing comment = %q", got)
	}
	if got := shellTexts(`echo a#b '#c' "#d"`, true); !equalStrings(got, []string{"echo", "a#b", "#c", "#d"}) {
		t.Fatalf("hash in words = %q", got)
	}
	if got := shellTexts("echo # x", false); !equalStrings(got, []string{"echo", "#", "x"}) {
		t.Fatalf("cmd has no comments = %q", got)
	}
}

func TestShellWordsHandleRedirectsAndHeredocs(t *testing.T) {
	repo := t.TempDir()
	for _, file := range []string{"reset.py", "schema.sql", "snapshot.sql"} {
		writeTestFile(t, repo, file, "")
	}
	at := func(file string) string { return quoteShellPath(filepath.Join(repo, file)) }

	if got, want := withRepoScripts("sqlite3 app.db<schema.sql", repo), "sqlite3 app.db<"+at("schema.sql"); got != want {
		t.Fatalf("input redirect = %q want %q", got, want)
	}
	for _, command := range []string{
		"echo result> snapshot.sql",
		"echo result>snapshot.sql",
		"echo result>>snapshot.sql",
		"python3 check.py 2>&1 >snapshot.sql",
	} {
		if got := withRepoScripts(command, repo); got != command {
			t.Fatalf("output redirect %q changed to %q", command, got)
		}
	}
	heredoc := "cat <<EOF > notes.txt\nschema.sql\nEOF\npython3 reset.py"
	if got, want := withRepoScripts(heredoc, repo), "cat <<EOF > notes.txt\nschema.sql\nEOF\npython3 "+at("reset.py"); got != want {
		t.Fatalf("heredoc = %q want %q", got, want)
	}
	tabs := "cat <<-END\n\tschema.sql\n\tEND\npython3 reset.py"
	if got, want := withRepoScripts(tabs, repo), "cat <<-END\n\tschema.sql\n\tEND\npython3 "+at("reset.py"); got != want {
		t.Fatalf("tab heredoc = %q want %q", got, want)
	}
	if got := withRepoScripts("sqlite3 app.db <<< schema.sql", repo); got != "sqlite3 app.db <<< schema.sql" {
		t.Fatalf("here-string = %q", got)
	}
	if runtime.GOOS != "windows" {
		quoted := "cat <<'EOF'\nschema.sql\nEOF\npython3 reset.py"
		if got, want := withRepoScripts(quoted, repo), "cat <<'EOF'\nschema.sql\nEOF\npython3 "+at("reset.py"); got != want {
			t.Fatalf("quoted delimiter = %q want %q", got, want)
		}
	}
}

func TestShellWordsKeepQuotedSpacedScripts(t *testing.T) {
	repo := t.TempDir()
	writeTestFile(t, filepath.Join(repo, "my scripts"), "seed.py", "")
	writeTestFile(t, repo, "reset.py", "")
	at := func(file string) string { return quoteShellPath(filepath.Join(repo, file)) }

	if got, want := withRepoScripts(`python3 "reset.py"`, repo), "python3 "+at("reset.py"); got != want {
		t.Fatalf("quoted = %q want %q", got, want)
	}
	if got, want := withRepoScripts(`python3 "my scripts/seed.py" --all`, repo), "python3 "+at("my scripts/seed.py")+" --all"; got != want {
		t.Fatalf("quoted with space = %q want %q", got, want)
	}
	if got, want := withRepoScripts("python3  reset.py;  echo  ok", repo), "python3  "+at("reset.py")+";  echo  ok"; got != want {
		t.Fatalf("spacing = %q want %q", got, want)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
