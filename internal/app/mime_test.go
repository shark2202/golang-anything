package app

import (
	"strings"
	"testing"
)

func TestMIMESha256Vectors(t *testing.T) {
	if got := sha256Hex(nil); got != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatalf("sha256(empty) = %s", got)
	}
	if got := sha256Hex([]byte("abc")); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("sha256(abc) = %s", got)
	}
}

// Python's email.message and Rust's lettre frame the same message differently;
// the parsed view must be identical.
func TestMIMEFormattingIgnoresMailerFraming(t *testing.T) {
	pythonMail := "MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"===py_bound===\"\r\n" +
		"To: Alice <alice@example.test>\r\n" +
		"From: =?utf-8?q?Caf=C3=A9?= <app@example.test>\r\n" +
		"Subject: =?utf-8?q?Welcome_=E2=80=94?=\r\n" +
		"\x20=?utf-8?b?IEFs?= =?utf-8?b?aWNl?=\r\n" +
		"Date: Mon, 24 Nov 2026 12:00:00 +0000\r\n" +
		"\r\n" +
		"--===py_bound===\r\n" +
		"Content-Type: multipart/alternative; boundary=\"===alt_py===\"\r\n" +
		"\r\n" +
		"--===alt_py===\r\n" +
		"Content-Type: text/plain; charset=\"utf-8\"\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"\r\n" +
		"Hello Alice =\r\n" +
		"from Caf=C3=A9!\r\n" +
		"--===alt_py===\r\n" +
		"Content-Type: text/html; charset=\"utf-8\"\r\n" +
		"Content-Transfer-Encoding: 7bit\r\n" +
		"\r\n" +
		"<p>Hello Alice</p>\r\n" +
		"--===alt_py===--\r\n" +
		"--===py_bound===\r\n" +
		"Content-Type: application/pdf\r\n" +
		"Content-Disposition: attachment; filename*=UTF-8''invoice%201.pdf\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"\r\n" +
		"JVBERi0xLjQ=\r\n" +
		"--===py_bound===--\r\n"

	lettreMail := "From: =?UTF-8?B?Q2Fmw6k=?= <app@example.test>\r\n" +
		"To: Alice <alice@example.test>\r\n" +
		"Subject: Welcome — Alice\r\n" +
		"Message-ID: <abc123@rust.local>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=lettre_outer_99\r\n" +
		"\r\n" +
		"--lettre_outer_99\r\n" +
		"Content-Type: multipart/alternative; boundary=lettre_inner_42\r\n" +
		"\r\n" +
		"--lettre_inner_42\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"\r\n" +
		"SGVsbG8gQWxpY2UgZnJvbSBDYWbDqSE=\r\n" +
		"--lettre_inner_42\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"\r\n" +
		"<p>Hello Alice</p>\r\n" +
		"--lettre_inner_42--\r\n" +
		"--lettre_outer_99\r\n" +
		"Content-Type: application/pdf; name=\"invoice 1.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"Content-Disposition: attachment; filename=\"invoice 1.pdf\"\r\n" +
		"\r\n" +
		"JVBERi0xLjQ=\r\n" +
		"--lettre_outer_99--\r\n"

	pyOut := FormatEmail(pythonMail)
	rsOut := FormatEmail(lettreMail)
	if pyOut != rsOut {
		t.Fatalf("framing changed the view:\n--- python\n%s\n--- lettre\n%s", pyOut, rsOut)
	}
	want := "From: Café <app@example.test>\n" +
		"To: Alice <alice@example.test>\n" +
		"Subject: Welcome — Alice\n" +
		"part text/plain\n" +
		"Hello Alice from Café!\n" +
		"part text/html\n" +
		"<p>Hello Alice</p>\n" +
		"attachment invoice 1.pdf (application/pdf, 8 bytes, sha256:" + sha256Hex([]byte("%PDF-1.4")) + ")\n"
	if pyOut != want {
		t.Fatalf("view =\n%s\nwant\n%s", pyOut, want)
	}
}

func TestMIMERFC2047ExoticEncodings(t *testing.T) {
	cases := []struct {
		name, raw, want string
	}{
		{
			name: "multibyte split across encoded words",
			raw:  "Subject: =?utf-8?q?=C3?= =?utf-8?q?=A9?=\r\n\r\nbody\r\n",
			want: "Subject: é\npart text/plain\nbody\n",
		},
		{
			name: "latin1 encoded word",
			raw:  "Subject: =?ISO-8859-1?Q?Caf=E9?= bar\r\n\r\nbody\r\n",
			want: "Subject: Café bar\npart text/plain\nbody\n",
		},
		{
			name: "windows-1252 through charset reader",
			raw:  "Subject: =?windows-1252?q?caf=E9?=\r\n\r\nbody\r\n",
			want: "Subject: café\npart text/plain\nbody\n",
		},
		{
			name: "invalid utf-8 byte in an encoded word is lossy",
			raw:  "Subject: =?utf-8?q?=FF?=\r\n",
			want: "Subject: �\npart text/plain\n",
		},
		{
			name: "adjacent words of one charset merge their raw bytes",
			raw:  "Subject: =?utf-8?b?b25l?= =?utf-8?b?dHdv?=\r\n\r\nx\r\n",
			want: "Subject: onetwo\npart text/plain\nx\n",
		},
		{
			name: "folded header value",
			raw:  "Subject: =?utf-8?q?one?=\r\n =?utf-8?q?two?=\r\n\r\nx\r\n",
			want: "Subject: onetwo\npart text/plain\nx\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := FormatEmail(c.raw); got != c.want {
				t.Fatalf("FormatEmail =\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}

func TestMIMEParametersAndCharsets(t *testing.T) {
	sha := sha256Hex([]byte("body"))
	cases := []struct {
		name, raw, want string
	}{
		{
			name: "RFC 2047 encoded plain filename parameter",
			raw:  "Content-Type: text/plain; name=\"=?utf-8?q?caf=C3=A9.txt?=\"\r\n\r\nbody",
			want: "attachment café.txt (text/plain, 4 bytes, sha256:" + sha + ")\n",
		},
		{
			name: "duplicate charset takes the last value",
			raw:  "Content-Type: text/plain; charset=utf-8; charset=iso-8859-1\r\n\r\ncaf\xe9",
			want: "part text/plain\ncafé\n",
		},
		{
			name: "invalid utf-8 text is replaced per invalid subsequence",
			raw:  "Content-Type: text/plain; charset=utf-8\r\n\r\nok\xff\xff",
			want: "part text/plain\nok��\n",
		},
		{
			name: "truncated utf-8 sequence is one replacement",
			raw:  "Content-Type: text/plain; charset=utf-8\r\n\r\nok\xe2\x82",
			want: "part text/plain\nok�\n",
		},
		{
			name: "latin1 text part",
			raw:  "Content-Type: text/plain; charset=iso-8859-1\r\n\r\ncaf\xe9",
			want: "part text/plain\ncafé\n",
		},
		{
			name: "base64 with whitespace",
			raw:  "Content-Type: text/plain\r\nContent-Transfer-Encoding: base64\r\n\r\nSGVs bG8=\r\n",
			want: "part text/plain\nHello\n",
		},
		{
			name: "quoted-printable soft breaks and escapes",
			raw:  "Content-Type: text/plain\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nsoft=\r\nbreak =3D =ZZ",
			want: "part text/plain\nsoftbreak = =ZZ\n",
		},
		{
			name: "RFC 2231 extended filename",
			raw:  "Content-Type: application/pdf; name*=UTF-8''invoice%201.pdf\r\n\r\n%PDF",
			want: "attachment invoice 1.pdf (application/pdf, 4 bytes, sha256:" + sha256Hex([]byte("%PDF")) + ")\n",
		},
		{
			name: "RFC 2231 continuation",
			raw:  "Content-Type: application/pdf\r\nContent-Disposition: attachment; filename*0*=UTF-8''invoice%20; filename*1*=1.pdf\r\n\r\n%PDF",
			want: "attachment invoice 1.pdf (application/pdf, 4 bytes, sha256:" + sha256Hex([]byte("%PDF")) + ")\n",
		},
		{
			name: "a media type without a slash is an attachment",
			raw:  "Content-Type: text\r\n\r\nabc",
			want: "attachment unnamed (text, 3 bytes, sha256:" + sha256Hex([]byte("abc")) + ")\n",
		},
		{
			name: "boundary lines may have trailing spaces",
			raw: "Content-Type: multipart/mixed; boundary=b\r\n\r\n" +
				"--b  \r\nContent-Type: text/plain\r\n\r\none\r\n--b-- \r\n",
			want: "part text/plain\none\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := FormatEmail(c.raw); got != c.want {
				t.Fatalf("FormatEmail =\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}

func TestMIMETruncatedHeaderBlockIsBody(t *testing.T) {
	// No blank line and no colon on the first line: the whole input is a text part.
	if got := FormatEmail("hello world\n"); got != "part text/plain\nhello world\n" {
		t.Fatalf("got %q", got)
	}
	// A colon on the first line means a header-only message.
	if got := FormatEmail("Subject: hi"); !strings.Contains(got, "Subject: hi\npart text/plain\n") {
		t.Fatalf("got %q", got)
	}
}

// These are the outputs of Rust's String::from_utf8_lossy for the same bytes.
func TestUTF8LossyMatchesRust(t *testing.T) {
	cases := []struct {
		bytes []byte
		want  string
	}{
		{[]byte{0xFF, 0xFF}, "��"},
		{[]byte{0xE2, 0x82}, "�"},
		{[]byte{0xE2, 0x82, 0x28}, "�("},
		{[]byte{0xF0, 0x9F, 0x92}, "�"},
		{[]byte{0xF0, 0x9F, 0x28}, "�("},
		{[]byte{0xC0, 0xAF}, "��"},
		{[]byte{0xED, 0xA0, 0x80}, "���"},
		{[]byte{0xE0, 0x80, 0x80}, "���"},
		{[]byte{0xF4, 0x90, 0x80, 0x80}, "����"},
		{[]byte{'o', 'k', 0xF0, 0x9F, 0x92}, "ok�"},
	}
	for _, c := range cases {
		if got := utf8Lossy(c.bytes); got != c.want {
			t.Fatalf("utf8Lossy(%v) = %q want %q", c.bytes, got, c.want)
		}
	}
}
