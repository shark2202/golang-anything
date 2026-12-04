package obligations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
)

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/a.py", "def a(x):\n    return x\n\ndef b(x):\n    return x\n")
	port := filepath.Join(root, "go", "a")
	if err := os.MkdirAll(port, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := gotarget.WriteManifest(port, model.Manifest{
		Lang: model.Python, Root: root, Unit: "src/a.py", SourceRoot: filepath.Join(root, "src"),
		Module: "a", Package: "a", GoModule: "golang-anything.local/a",
		Functions: []model.Func{
			{Name: "a", GoName: "A", Fallible: true},
			{Name: "b", GoName: "B", Fallible: true},
		},
	}); err != nil {
		t.Fatal(err)
	}
	write("go/a/cases.jsonl", `{"fn":"a","args":[1],"ok":1}`+"\n")
	return root
}

func TestBuildAndEvidence(t *testing.T) {
	root := fixture(t)
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	if ledger.Language != model.Python || ledger.Shape != "library" {
		t.Fatalf("ledger = %+v", ledger)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	for _, id := range []string{"export:src/a.py#a", "export:src/a.py#b"} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	if e := ev.For("export:src/a.py#a"); e == nil || e.Uncovered || len(e.Covered) == 0 {
		t.Fatalf("a evidence = %+v", e)
	}
	if e := ev.For("export:src/a.py#b"); e == nil || !e.Uncovered {
		t.Fatalf("b evidence = %+v", e)
	}
}

func TestWaiveAttestStanding(t *testing.T) {
	root := fixture(t)
	ledger, err := Build(root, "")
	if err != nil {
		t.Fatal(err)
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := LoadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	if standing := Check(ledger, ev, dec); standing.Passed {
		t.Fatal("nothing recorded and nothing attested should not stand")
	}
	if _, err := Waive(root, []string{"export:src/a.py#a"}, "made up"); err == nil {
		t.Fatal("waiving a covered obligation was accepted")
	}
	if _, err := Waive(root, []string{"export:src/a.py#b"}, " "); err == nil {
		t.Fatal("empty reason was accepted")
	}
	waived, err := Waive(root, []string{"export:*#b"}, "kept in Python")
	if err != nil {
		t.Fatal(err)
	}
	if len(waived) != 1 || waived[0] != "export:src/a.py#b" {
		t.Fatalf("waived = %v", waived)
	}
	if _, err := Attest(root, []Family{FamilyExport}, "all"); err == nil {
		t.Fatal("attesting the complete export family was accepted")
	}
	for _, family := range []Family{FamilyCommand, FamilyFlag, FamilyRoute, FamilyEnv, FamilyErrorPath} {
		if _, err := Attest(root, []Family{family}, "checked by hand"); err != nil {
			t.Fatalf("attest %s: %v", family, err)
		}
	}
	dec, err = LoadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err = Build(root, "")
	if err != nil {
		t.Fatal(err)
	}
	ev, err = CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	if standing := Check(ledger, ev, dec); !standing.Passed {
		t.Fatalf("standing blockers = %+v", standing.Blockers)
	}
	if _, err := Attest(root, []Family{FamilyCommand}, "again"); err == nil {
		t.Fatal("attesting the same ledger twice was accepted")
	}
	// A changed family invalidates its attestation: add a recorded command.
	appDir := filepath.Join(root, "go", "app-cases")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "golang-anything.json"), []byte(`{"schema":"golang-anything/app-cases@1","name":"a","run":["python3","app.py"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "cases.jsonl"), []byte(`{"name":"run","args":["serve"],"expect":{"exit":0}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ledger, err = Build(root, "")
	if err != nil {
		t.Fatal(err)
	}
	dec, err = LoadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	ev, err = CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	standing := Check(ledger, ev, dec)
	found := false
	for _, b := range standing.Blockers {
		if b.Kind == "attest" && b.Family == FamilyCommand {
			found = true
		}
	}
	if !found {
		t.Fatalf("changed ledger did not invalidate attestation: %+v", standing.Blockers)
	}
}

func TestBindAndWrite(t *testing.T) {
	root := fixture(t)
	bound, err := Bind(root, []string{"export:src/a.py#b"}, "the original kept it")
	if err != nil {
		t.Fatal(err)
	}
	if len(bound) != 1 {
		t.Fatalf("bound = %v", bound)
	}
	dec, err := LoadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	if !dec.Bound("export:src/a.py#b") {
		t.Fatal("bind was not readable")
	}
	if _, err := os.Stat(filepath.Join(root, BindingsFile)); err != nil {
		t.Fatalf("bindings file: %v", err)
	}
	ledger, err := Build(root, "")
	if err != nil {
		t.Fatal(err)
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteLedger(root, ledger); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteEvidence(root, ev); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{LedgerFile, EvidenceFile} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
	}
}

func TestSourceSurfaceScan(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/cli.ts", `import { program } from 'commander';
program.command('serve').option('-p, --port <n>');
const token = process.env.API_TOKEN;
app.get('/users/:id', handler);
program.command(name);
`)
	ledger, err := Build(root, model.Ts)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]Obligation{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = o
	}
	for _, id := range []string{"command:serve", "flag:p", "flag:port", "env:API_TOKEN", "route:GET /users/:id"} {
		if _, ok := ids[id]; !ok {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
	// A command built from a variable is a site; the command family stays open.
	var command ReportState
	for _, f := range ledger.Families {
		if f.Family == FamilyCommand {
			command = ReportState{f.Completeness, f.Reason}
		}
	}
	if command.Completeness != Partial {
		t.Fatalf("command family = %+v", command)
	}
	if len(ledger.Unresolved) == 0 {
		t.Fatal("dynamic command did not leave an unresolved site")
	}
}

type ReportState struct {
	Completeness Completeness
	Reason       string
}

func TestSourceRouteEvidenceAndEnv(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/app.py", `import os
from flask import Flask
app = Flask(__name__)
TOKEN = os.environ["API_TOKEN"]
@app.route("/users/<id>")
def user(id): return id
`)
	write("go/app-cases/golang-anything.json", `{"schema":"golang-anything/app-cases@1","name":"app","run":["python3","app.py"],"http":{"run":["python3","app.py"],"port":0}}`)
	write("go/app-cases/http/cases.jsonl", `{"name":"user","request":{"method":"GET","path":"/users/42"},"expect":{"status":200}}`+"\n")
	write("go/app-cases/cases.jsonl", `{"name":"run","args":[],"env":{"API_TOKEN":"x"},"expect":{"exit":0}}`+"\n")
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	route := ev.For("route:GET /users/<id>")
	if route == nil || route.Uncovered {
		t.Fatalf("route evidence = %+v", route)
	}
	env := ev.For("env:API_TOKEN")
	if env == nil || env.Uncovered {
		t.Fatalf("env evidence = %+v", env)
	}
}

func TestFallbacksClassifyWriteAndWaive(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/a.py", "def a():\n    return 1\n")
	write("go/app-cases/golang-anything.json", `{"schema":"golang-anything/app-cases@1","name":"app","run":["python3","app.py"]}`)
	write("go/app-cases/cases.jsonl", `{"name":"serve","args":["serve"],"expect":{"exit":0}}`+"\n")
	journal := filepath.Join(t.TempDir(), "journal.jsonl")
	write(filepath.Base(journal), `{"v":1,"kind":"cli","args":["serve"],"status":0}
{"v":1,"kind":"cli","args":["unknown"],"status":0}
{"v":1,"kind":"cli","args":["bad"],"status":2}
{"v":1,"kind":"skipped","bytes":70000,"fnv":"af63dc4c8601ec8c"}
`)
	// The journal lives outside the repo; write it with its absolute path.
	writePath := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writePath(journal, `{"v":1,"kind":"cli","args":["serve"],"status":0}
{"v":1,"kind":"cli","args":["unknown"],"status":0}
{"v":1,"kind":"cli","args":["bad"],"status":2}
{"v":1,"kind":"skipped","bytes":70000,"fnv":"af63dc4c8601ec8c"}
`)
	report, err := RunFallbacks([]string{journal}, root, true, "")
	if err != nil {
		t.Fatal(err)
	}
	classes := map[string]string{}
	for _, e := range report.Entries {
		classes[e.Summary] = e.Classification
	}
	want := map[string]string{
		"serve":        "recorded",
		"unknown":      "outside",
		"bad":          "refused",
		"(unreadable)": "unreadable",
	}
	for summary, class := range want {
		if classes[summary] != class {
			t.Errorf("%s = %q, want %q (all %+v)", summary, classes[summary], class, report.Entries)
		}
	}
	ledger, err := Build(root, "")
	if err != nil {
		t.Fatal(err)
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := LoadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	standing, err := CheckWithFallbacks(root, ledger, ev, dec)
	if err != nil {
		t.Fatal(err)
	}
	var fallbackIDs []string
	for _, b := range standing.Blockers {
		if b.Kind == "fallback" {
			fallbackIDs = append(fallbackIDs, b.ID)
		}
	}
	if len(fallbackIDs) != 2 {
		t.Fatalf("fallback blockers = %+v", standing.Blockers)
	}
	if _, err := Waive(root, []string{fallbackIDs[0]}, "kept for later"); err != nil {
		t.Fatal(err)
	}
	dec, err = LoadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	standing, err = CheckWithFallbacks(root, ledger, ev, dec)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range standing.Blockers {
		if b.Kind == "fallback" && b.ID == fallbackIDs[0] {
			t.Fatalf("waived fallback still blocks: %+v", b)
		}
	}
	// --inputs creates a new file and never overwrites one.
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if _, err := RunFallbacks([]string{journal}, root, false, inputs); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(inputs); err != nil {
		t.Fatalf("inputs: %v", err)
	}
	if _, err := RunFallbacks([]string{journal}, root, false, inputs); err == nil {
		t.Fatal("--inputs overwrote an existing file")
	}
}

func TestErrorPathObligationsAndEvidence(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/a.py", "def fail(x):\n    if x < 0:\n        raise ValueError('negative')\n    return x\n")
	port := filepath.Join(root, "go", "a")
	if err := os.MkdirAll(port, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := gotarget.WriteManifest(port, model.Manifest{
		Lang: model.Python, Root: root, Unit: "src/a.py", Module: "a", Package: "a",
		Functions: []model.Func{{Name: "fail", Fallible: true}},
	}); err != nil {
		t.Fatal(err)
	}
	write("go/a/cases.jsonl", `{"fn":"fail","args":[-1],"err":"ValueError: negative"}`+"\n")
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	var errorID string
	for _, o := range ledger.Obligations {
		if o.Family == FamilyErrorPath {
			errorID = o.ID
		}
	}
	if errorID == "" {
		t.Fatalf("no error-path obligation in %+v", ledger.Obligations)
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	if e := ev.For(errorID); e == nil || e.Uncovered {
		t.Fatalf("error evidence = %+v", e)
	}
	for _, f := range ledger.Families {
		if f.Family == FamilyErrorPath && f.Completeness != Enumerated {
			t.Fatalf("error-path family = %+v", f)
		}
	}
}

func TestSourceSurfaceForms(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/app.ts", `import express from 'express';
import { Command } from 'commander';
const router = express.Router();
app.use('/api', router);
router.get('/users/:id', h);
app.route('/health').get(h).post(h2);
app.get(['/a', '/b'], h);
new Command('serve').option('-p, --port <n>');
const { API_TOKEN, HOME: home } = process.env;
`)
	ledger, err := Build(root, model.Ts)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	for _, id := range []string{
		"command:serve", "flag:p", "flag:port", "env:API_TOKEN", "env:HOME",
		"route:GET /api/users/:id", "route:GET /health", "route:POST /health",
		"route:GET /a", "route:GET /b",
	} {
		if !ids[id] {
			t.Errorf("TS missing %s in %v", id, ids)
		}
	}

	root2 := t.TempDir()
	write2 := func(rel, text string) {
		path := filepath.Join(root2, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write2("src/app.py", `import argparse, sys
from flask import Flask, Blueprint
from fastapi import APIRouter, FastAPI
from os import environ as env, getenv

parser = argparse.ArgumentParser()
sub = parser.add_subparsers()
serve = sub.add_parser('serve')
serve.add_argument('-p', '--port', type=int)
serve.add_argument('target')

@click.command('run')
@click.option('-v', '--verbose', is_flag=True)
def run(): pass

@click.group()
def tools(): pass

app = Flask(__name__)
bp = Blueprint('bp', __name__, url_prefix='/v1')

@bp.route('/users/<id>', methods=['GET', 'POST'])
def user(id): return id

@bp.get('/short')
def short(): pass

api = APIRouter(prefix='/api')
@api.delete('/item')
def item(): pass
app.include_router(api, prefix='/v2')

path('home/', view)
include('other.urls')

token = env['TOKEN']
other = getenv('OTHER')
args = sys.argv[1:]
parser.parse_args(args)
`)
	ledger2, err := Build(root2, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	ids2 := map[string]bool{}
	for _, o := range ledger2.Obligations {
		ids2[o.ID] = true
	}
	for _, id := range []string{
		"command:serve", "command:run", "command:tools",
		"flag:p", "flag:port", "flag:target", "flag:v", "flag:verbose",
		"route:GET /v1/users/<id>", "route:POST /v1/users/<id>", "route:GET /v1/short",
		"route:DELETE /v2/api/item", "route:ANY /home",
		"env:TOKEN", "env:OTHER",
	} {
		if !ids2[id] {
			t.Errorf("Python missing %s in %v", id, ids2)
		}
	}
	// include() and the raw sys.argv read must be sites; argparse itself is not.
	var hasInclude, hasArgv bool
	for _, u := range ledger2.Unresolved {
		if u.Family == FamilyRoute {
			hasInclude = true
		}
		if u.Family == FamilyCommand && strings.Contains(u.Reason, "sys.argv") {
			hasArgv = true
		}
	}
	if !hasInclude {
		t.Error("include() did not leave a route site")
	}
	if hasArgv {
		t.Error("sys.argv with argparse should not be a site")
	}
}

func TestSurfaceMoreForms(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/server.ts", `import yargs from 'yargs';
import { Controller, Get, Post } from '@nestjs/common';
import Fastify from 'fastify';
yargs.options({ verbose: { alias: 'v', type: 'boolean' }, output: { type: 'string' } });
const fastify = Fastify();
fastify.route({ method: 'GET', url: '/items/:id', handler });
@Controller('users')
class Users {
  @Get(':id') one() {}
  @Post() create() {}
}
`)
	write("src/app.py", `import optparse
from os import environ
environment = environ.setdefault('MODE', 'dev')
parser = optparse.OptionParser()
parser.add_option('-n', '--name', dest='name')
app.add_url_rule('/rule', view_func=view, methods=['GET', 'PUT'])
@api.api_route('/multi', methods=['GET', 'DELETE'])
def multi(): pass
url(r'^legacy/$', view)
`)
	ledger, err := Build(root, model.Ts)
	if err != nil {
		t.Fatal(err)
	}
	// The same root has Python and TS; query the ledger for both languages.
	tsIDs := map[string]bool{}
	for _, o := range ledger.Obligations {
		tsIDs[o.ID] = true
	}
	for _, id := range []string{
		"flag:verbose", "flag:v", "flag:output",
		"route:GET /items/:id",
		"route:GET /users/:id", "route:POST /users",
	} {
		if !tsIDs[id] {
			t.Errorf("TS missing %s in %v", id, tsIDs)
		}
	}
	py, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	pyIDs := map[string]bool{}
	for _, o := range py.Obligations {
		pyIDs[o.ID] = true
	}
	for _, id := range []string{
		"flag:n", "flag:name", "env:MODE",
		"route:GET /rule", "route:PUT /rule",
		"route:GET /multi", "route:DELETE /multi",
	} {
		if !pyIDs[id] {
			t.Errorf("Python missing %s in %v", id, pyIDs)
		}
	}
	// A regex route cannot be named as a path; it is a site, not a route.
	if pyIDs["route:GET /legacy"] {
		t.Errorf("regex route was listed as a path: %v", pyIDs)
	}
	regexSite := false
	for _, u := range py.Unresolved {
		if u.Family == FamilyRoute && strings.Contains(u.Reason, "regular expression") {
			regexSite = true
		}
	}
	if !regexSite {
		t.Error("regex route did not leave a route site")
	}
}

func TestTSSurfaceEnvSources(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "env.ts"), []byte(`const token = process.env.API_TOKEN;
const bracket = process.env["BRACKET_TOKEN"];
const bun = Bun.env.BUN_VAR;
const vite = import.meta.env.VITE_FLAG;
const dev = import.meta.env.DEV;
const deno = Deno.env.get("DENO_VAR");
const spread = { ...process.env };
const whole = Deno.env.toObject();
import { env } from 'node:process';
`), 0o644); err != nil {
		t.Fatal(err)
	}
	ledger, err := Build(root, model.Ts)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	for _, id := range []string{
		"env:API_TOKEN", "env:BRACKET_TOKEN", "env:BUN_VAR",
		"env:VITE_FLAG", "env:DENO_VAR",
	} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
	// Vite's own constants are not environment variables.
	if ids["env:DEV"] {
		t.Errorf("Vite constant was listed as an environment variable: %v", ids)
	}
	sites := map[string]string{}
	for _, u := range ledger.Unresolved {
		if u.Family == FamilyEnv {
			sites[u.Site] = u.Reason
		}
	}
	if len(sites) < 3 {
		t.Errorf("whole-object and alias reads should leave env sites, got %v", sites)
	}
}

func TestTSRouteNeedsAHandler(t *testing.T) {
	root := t.TempDir()
	code := `const cache = new Map<string, string>();
cache.get('/cached');
app.get('/users', handler);
app.get('/health');
app.get(['/a', '/b'], handler);
app.get(['/c', '/d']);
`
	if err := os.WriteFile(filepath.Join(root, "app.ts"), []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	ledger, err := Build(root, model.Ts)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	for _, id := range []string{"route:GET /users", "route:GET /a", "route:GET /b"} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
	// A route-shaped call with no argument after the path reads a value, not
	// a route (a Map, an express setting).
	for _, id := range []string{"route:GET /cached", "route:GET /health", "route:GET /c", "route:GET /d"} {
		if ids[id] {
			t.Errorf("call without a handler was listed as a route: %s in %v", id, ids)
		}
	}
}

func TestPythonArgvSites(t *testing.T) {
	root := t.TempDir()
	code := `import sys
from sys import argv as cli
parser.parse_args(sys.argv[1:])
name = cli[1]
count = len(sys.argv)
prog = sys.argv[0]
`
	if err := os.WriteFile(filepath.Join(root, "cli.py"), []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bare.py"), []byte("from sys import argv\nvalue = argv[1]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	sites := map[string]bool{}
	for _, u := range ledger.Unresolved {
		if u.Family == FamilyCommand && strings.Contains(u.Reason, "sys.argv") {
			sites[u.Site] = true
		}
	}
	// The parser consumes its arguments and sys.argv[0] is the program name;
	// every other read is an unenumerated argument, including through
	// `from sys import argv` (with or without a rename).
	if len(sites) != 3 || !sites["cli.py:4"] || !sites["cli.py:5"] || !sites["bare.py:2"] {
		t.Errorf("want sites at cli.py:4, cli.py:5 and bare.py:2, got %v", sites)
	}
}

func TestPythonFlaskMultilinePrefixes(t *testing.T) {
	root := t.TempDir()
	code := `from flask import Flask, Blueprint
from fastapi import APIRouter
app = Flask(__name__)
app.include_router(
    api,
    prefix="/outer",
)
api = APIRouter(prefix="/inner")

@api.get("/thing")
def thing(): pass

bp = Blueprint(
    "bp", __name__,
    url_prefix="/bp",
)
app.register_blueprint(
    bp,
    url_prefix="/mount",
)

@bp.route("/leaf")
def leaf(): pass

app.register_blueprint(other, url_prefix=settings.PREFIX)
`
	if err := os.WriteFile(filepath.Join(root, "app.py"), []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	// The registration is applied after the constructor even when it is
	// written first, and a call split over lines is composed too.
	for _, id := range []string{
		"route:GET /outer/inner/thing",
		"route:GET /mount/bp/leaf",
	} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
	foundSite := false
	for _, u := range ledger.Unresolved {
		if u.Family == FamilyRoute && strings.Contains(u.Reason, "not a string literal") {
			foundSite = true
		}
	}
	if !foundSite {
		t.Error("non-literal registration prefix did not leave a route site")
	}
}

func TestTyperParameters(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cli.py"), []byte(`import typer
app = typer.Typer()

@app.command()
def hello(name: str, count: int = typer.Option(1, '--count', '-c'), loud: bool = False):
    pass

@app.command('serve')
def serve(
    port: int = typer.Option(8000, '--port', '-p'),
    target: str = typer.Argument('all'),
):
    pass
`), 0o644); err != nil {
		t.Fatal(err)
	}
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	for _, id := range []string{"command:hello", "command:serve", "flag:name", "flag:count", "flag:c", "flag:loud", "flag:port", "flag:p", "flag:target"} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
	for _, u := range ledger.Unresolved {
		if u.Family == FamilyFlag {
			t.Errorf("typer flags unexpectedly unresolved: %+v", u)
		}
	}
}

func TestMountPrefixComposition(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server.ts"), []byte(`import Router from '@koa/router';
import { Hono } from 'hono';
import Fastify from 'fastify';
const koa = new Router({ prefix: '/koa' });
koa.get('/one', h);
const app = new Hono();
const sub = new Hono();
app.route('/sub', sub);
sub.get('/two', h);
const fastify = Fastify();
async function plugin(f) { f.get('/three', h); }
fastify.register(plugin, { prefix: '/v1' });
`), 0o644); err != nil {
		t.Fatal(err)
	}
	ledger, err := Build(root, model.Ts)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	for _, id := range []string{"route:GET /koa/one", "route:GET /sub/two", "route:GET /v1/three"} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
	for _, u := range ledger.Unresolved {
		if u.Family == FamilyRoute {
			t.Errorf("mount unexpectedly unresolved: %+v", u)
		}
	}
}

func TestStarletteAndAiohttpRoutes(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "web.py"), []byte(`from starlette.routing import Route, Mount
routes = [Route('/star', endpoint, methods=['GET', 'POST'])]
app.router.add_get('/aio', handler)
app.router.add_route('PUT', '/aio2', handler)
web.post('/web', handler)
Mount('/mounted', routes=[])
`), 0o644); err != nil {
		t.Fatal(err)
	}
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	for _, id := range []string{"route:GET /star", "route:POST /star", "route:GET /aio", "route:PUT /aio2", "route:POST /web"} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
	foundMount := false
	for _, u := range ledger.Unresolved {
		if u.Family == FamilyRoute && strings.Contains(u.Reason, "Mount") {
			foundMount = true
		}
	}
	if !foundMount {
		t.Error("Mount did not leave a route site")
	}
}

func TestDjangoIncludeComposition(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/myapp/urls.py", `from django.urls import path, include
urlpatterns = [
    path('users/', users),
    path('api/', include('myapp.api.urls')),
    path('v2/', include('myapp.api.urls')),
    path('missing/', include('other.urls')),
]
`)
	write("src/myapp/api/urls.py", `from django.urls import path
urlpatterns = [
    path('items/', items),
    path('deep/', include('myapp.api.sub.urls')),
]
`)
	write("src/myapp/api/sub/urls.py", `from django.urls import path
urlpatterns = [path('leaf/', leaf)]
`)
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	for _, id := range []string{
		"route:ANY /users", "route:ANY /api/items", "route:ANY /v2/items",
		"route:ANY /api/deep/leaf", "route:ANY /v2/deep/leaf",
	} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
	// An included URLconf's routes never appear at the root, and the mount
	// path of an include is not a route of its own.
	for _, id := range []string{
		"route:ANY /items", "route:ANY /deep/leaf",
		"route:ANY /api", "route:ANY /v2", "route:ANY /missing",
	} {
		if ids[id] {
			t.Errorf("include was listed as a route: %s in %v", id, ids)
		}
	}
	foundMissing := false
	for _, u := range ledger.Unresolved {
		if u.Family == FamilyRoute && strings.Contains(u.Reason, "cannot find") {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Error("unresolved include did not leave a route site")
	}
}

func TestDjangoMultilinePath(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/urls.py", `from django.urls import path, include
urlpatterns = [
    path(
        "api/",
        include(
            "myapp.api.urls"
        ),
    ),
    path(
        "home/",
        home,
    ),
    path("v2/", include(patterns)),
]
`)
	write("src/myapp/api/urls.py", `from django.urls import path
urlpatterns = [
    path(
        "items/",
        items,
    ),
]
`)
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	for _, id := range []string{"route:ANY /api/items", "route:ANY /home"} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
	// A mount path is not a route, even when the call is split over lines.
	for _, id := range []string{"route:ANY /api", "route:ANY /v2"} {
		if ids[id] {
			t.Errorf("mount was listed as a route: %s in %v", id, ids)
		}
	}
}

func TestDjangoIncludeKeepsSameNamedRoutes(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/urls.py", `from django.urls import path, include
urlpatterns = [
    path('users/', include('users.urls')),
    path('admin/', include('admin.urls')),
]
`)
	write("src/users/urls.py", `from django.urls import path
urlpatterns = [path('', index)]
`)
	write("src/admin/urls.py", `from django.urls import path
urlpatterns = [path('', index)]
`)
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	// Two included URLconfs declare the same path (""); both must survive the
	// composition under their own prefixes.
	for _, id := range []string{"route:ANY /users/", "route:ANY /admin/"} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
}

func TestDjangoIncludeAmbiguousModule(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/urls.py", `from django.urls import path, include
urlpatterns = [path('api/', include('pkg.urls'))]
`)
	write("a/pkg/urls.py", `from django.urls import path
urlpatterns = [path('one/', one)]
`)
	write("b/pkg/urls.py", `from django.urls import path
urlpatterns = [path('two/', two)]
`)
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	if ids["route:ANY /api/one"] || ids["route:ANY /api/two"] {
		t.Errorf("an ambiguous module was resolved anyway: %v", ids)
	}
	ambiguous := false
	for _, u := range ledger.Unresolved {
		if u.Family == FamilyRoute && strings.Contains(u.Reason, "more than one file") {
			ambiguous = true
		}
	}
	if !ambiguous {
		t.Error("ambiguous include module did not leave a route site")
	}
}

func TestDjangoIncludeCycleEnds(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/a/urls.py", `from django.urls import path, include
urlpatterns = [
    path('a/', a_view),
    path('b/', include('b.urls')),
]
`)
	write("src/b/urls.py", `from django.urls import path, include
urlpatterns = [
    path('b/', b_view),
    path('a/', include('a.urls')),
]
`)
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	cycle := false
	for _, u := range ledger.Unresolved {
		if u.Family == FamilyRoute && strings.Contains(u.Reason, "cycle") {
			cycle = true
		}
	}
	if !cycle {
		t.Error("include cycle did not leave a route site")
	}
}
