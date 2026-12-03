# Third-party notices

golang-anything itself is released under the MIT License (see `LICENSE`).
This file lists the third-party Go modules compiled into the tool or used by
its tests, with the license each is distributed under. Full license texts are
in `licenses/`.

## Runtime dependencies

| Module | Version | License | Used for | License text |
|---|---|---|---|---|
| github.com/BurntSushi/toml | v1.4.0 | MIT | Reading `pyproject.toml` and other TOML manifests | `licenses/toml-COPYING.txt` |
| github.com/bmatcuk/doublestar/v4 | v4.8.1 | MIT | Glob matching for app HTTP response rules (effects) | `licenses/doublestar-LICENSE.txt` |
| github.com/odvcencio/gotreesitter | v0.58.0 | MIT (bundled grammars have their own licenses) | Tree-sitter parsing for TypeScript/JavaScript, Python, Java and Ruby | `licenses/gotreesitter-LICENSE.txt`, `licenses/gotreesitter-THIRD_PARTY_NOTICES.txt` |
| github.com/santhosh-tekuri/jsonschema/v6 | v6.0.3 | Apache-2.0 | Validating machine-readable output against `internal/schema/schemas/*.json` | `licenses/jsonschema-LICENSE.txt` |
| github.com/sabhiram/go-gitignore | v0.0.0-20210923224102-525f6e181f06 | MIT | Applying `.gitignore`/`.ignore` while walking repositories | `licenses/go-gitignore-LICENSE.txt` |
| github.com/tetratelabs/wazero | v1.9.0 | Apache-2.0 | Loading, validating and compiling Go `GOOS=js` WASM without Node | `licenses/wazero-LICENSE.txt`, `licenses/wazero-NOTICE.txt` |
| golang.org/x/text | v0.22.0 | BSD-3-Clause | Full Unicode lowercasing for PEP 503 Python package names (also used by jsonschema/v6) | `licenses/x-text-LICENSE.txt`, `licenses/x-text-PATENTS.txt` |
| gopkg.in/yaml.v3 | v3.0.1 | MIT OR Apache-2.0 | Reading conda `environment.yml`/`environment.yaml` manifests | `licenses/yaml-gopkg-LICENSE.txt`, `licenses/yaml-gopkg-NOTICE.txt` |

### gotreesitter bundled grammars

gotreesitter vendors 206 tree-sitter grammar repositories and 14 highlight
query files. Most are MIT, but some are Apache-2.0, ISC, BSD, CC0, MPL-2.0,
GPL-3.0, WTFPL or Unlicense. The complete per-grammar list, with the exact
upstream commit, is in `licenses/gotreesitter-THIRD_PARTY_NOTICES.txt`. A
downstream consumer that embeds gotreesitter takes on the obligations of the
copyleft entries listed there (GPL-3.0 and MPL-2.0); golang-anything does not
modify those vendored grammar files.

## Test-only dependencies

These modules are imported only from `_test.go` files and are not part of the
built command.

| Module | Version | License | Used for | License text |
|---|---|---|---|---|
| github.com/google/go-cmp | v0.7.0 | BSD-3-Clause | Structural diffs in tests | `licenses/go-cmp-LICENSE.txt` |
| github.com/stretchr/testify | v1.12.1 | MIT | Assertions and requirements in tests | `licenses/testify-LICENSE.txt` |
| go.yaml.in/yaml/v3 | v3.0.5 | MIT OR Apache-2.0 | YAML assertions in testify | `licenses/yaml-v3-LICENSE.txt`, `licenses/yaml-v3-NOTICE.txt` |
| github.com/kr/text | v0.2.0 | MIT | Transitive test dependency of gopkg.in/yaml.v3 | `licenses/kr-text-LICENSE.txt` |

## WASM runtime note

The WASM bridge still uses Node's `wasm_exec.cjs` to run `GOOS=js` modules and
to exercise `GoCall`/`GoFree` at runtime. wazero validates the module, its
`gojs`/`syscall/js` imports, its `run`/memory exports and its ABI symbol names
without Node; it does not execute the Go `gojs` ABI.


## Test fixtures

| Project | Commit | License | Used for | License text |
|---|---|---|---|---|
| Fuse.js | `edf2fb6` | Apache-2.0 | `testdata/real/fuse/src` (the official relevance case's original; relative imports get `.ts` extensions) | `testdata/real/fuse/LICENSE` |
