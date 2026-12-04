#!/usr/bin/env python3
"""Tests for scripts/ast_contract.py: lexers, normalizer, classification, aliases.

Run with:
    python3 -m unittest discover -s scripts -p 'test_*.py'

The tests use synthetic text so they pass in a standalone golang-anything checkout.
The alias and whole-repository checks skip when the parent rust-anything is absent.
"""
from __future__ import annotations

import unittest
from unittest import mock

import ast_contract as ac


class NormalizeTest(unittest.TestCase):
    def test_snake_and_camel_are_equal(self):
        self.assertEqual(ac.normalize("snake_case"), ac.normalize("SnakeCase"))
        self.assertEqual(ac.normalize("ParsePyType"), "parsepytype")

    def test_separators_are_removed(self):
        self.assertEqual(ac.normalize("a-b.c/d_e"), "abcde")
        self.assertEqual(ac.normalize("JSON2Value"), "json2value")

    def test_empty(self):
        self.assertEqual(ac.normalize(""), "")


class ModuleNameTest(unittest.TestCase):
    def test_plain_file(self):
        self.assertEqual(ac.module_name(ac.RUST_SRC / "analyze.rs"), "analyze")

    def test_mod_rs(self):
        self.assertEqual(ac.module_name(ac.RUST_SRC / "ts" / "mod.rs"), "ts")

    def test_lib_and_main_become_root(self):
        self.assertEqual(ac.module_name(ac.RUST_SRC / "lib.rs"), "lib")
        self.assertEqual(ac.module_name(ac.RUST_SRC / "main.rs"), "lib")


class RustLexerTest(unittest.TestCase):
    def test_raw_strings_are_ignored(self):
        text = 'const T: &str = r#"pub fn fake() {}"#;\npub fn real() {}\n'
        code = ac.strip_rust_code(text)
        self.assertNotIn("pub fn fake", code)
        self.assertIn("pub fn real", code)

    def test_hashed_raw_strings_are_ignored(self):
        text = 'const T: &str = r##"pub fn fake() {}"##;\npub fn real() {}\n'
        code = ac.strip_rust_code(text)
        self.assertNotIn("pub fn fake", code)
        self.assertIn("pub fn real", code)

    def test_normal_strings_are_ignored(self):
        text = 'const T: &str = "pub fn fake() {}";\npub fn real() {}\n'
        code = ac.strip_rust_code(text)
        self.assertNotIn("pub fn fake", code)
        self.assertIn("pub fn real", code)

    def test_byte_strings_and_raw_byte_strings_are_ignored(self):
        text = (
            'const A: &[u8] = b"pub fn fake1() {}";\n'
            'const B: &[u8] = br#"pub fn fake2() {}"#;\n'
            "pub fn real() {}\n"
        )
        code = ac.strip_rust_code(text)
        self.assertNotIn("pub fn fake1", code)
        self.assertNotIn("pub fn fake2", code)
        self.assertIn("pub fn real", code)

    def test_comments_are_ignored(self):
        text = "// pub fn fake1() {}\n/* pub fn fake2() {} */\npub fn real() {}\n"
        code = ac.strip_rust_code(text)
        self.assertNotIn("pub fn fake1", code)
        self.assertNotIn("pub fn fake2", code)
        self.assertIn("pub fn real", code)

    def test_nested_block_comments(self):
        text = "/* outer /* inner */ pub fn fake() {} */\npub fn real() {}\n"
        code = ac.strip_rust_code(text)
        self.assertNotIn("pub fn fake", code)
        self.assertIn("pub fn real", code)

    def test_comment_markers_inside_strings_do_not_start_comments(self):
        # A bare block-comment scanner would treat the "/" pair inside these two
        # strings as one long comment and swallow the function between them.
        text = (
            'const OPEN: &str = "/*";\n'
            "pub fn real() {}\n"
            'const CLOSE: &str = "*/";\n'
        )
        code = ac.strip_rust_code(text)
        self.assertIn("pub fn real", code)

    def test_char_literal_quotes_do_not_start_strings(self):
        text = (
            "fn f() {\n"
            "    let quote = '\"';\n"
            "    let slash = '/';\n"
            "}\n"
            "pub fn real() {}\n"
        )
        code = ac.strip_rust_code(text)
        self.assertIn("pub fn real", code)

    def test_lifetimes_are_not_char_literals(self):
        text = "fn f<'a>(x: &'a str) -> &'a str { x }\npub fn real() {}\n"
        code = ac.strip_rust_code(text)
        self.assertIn("pub fn real", code)


class RustTestItemsTest(unittest.TestCase):
    def test_inline_test_module_is_removed(self):
        text = (
            "pub fn keep() {}\n"
            "#[cfg(test)]\n"
            "mod tests {\n"
            "    pub fn helper() {}\n"
            "    mod nested { pub fn deeper() {} }\n"
            "}\n"
            "pub fn keep_too() {}\n"
        )
        code, ignored, modules = ac.strip_test_items(ac.strip_rust_code(text))
        self.assertIn("pub fn keep", code)
        self.assertIn("pub fn keep_too", code)
        self.assertNotIn("pub fn helper", code)
        self.assertNotIn("pub fn deeper", code)
        self.assertEqual(set(ignored), {"helper", "deeper"})
        self.assertEqual(modules, set())

    def test_cfg_test_module_declaration_is_collected(self):
        text = "pub fn a() {}\n#[cfg(test)]\nmod js_number;\n"
        code, _, modules = ac.strip_test_items(ac.strip_rust_code(text))
        self.assertIn("pub fn a", code)
        self.assertIn("js_number", modules)

    def test_cfg_test_on_single_item(self):
        text = "#[cfg(test)]\npub fn helper() {}\npub fn keep() {}\n"
        code, ignored, _ = ac.strip_test_items(ac.strip_rust_code(text))
        self.assertIn("pub fn keep", code)
        self.assertNotIn("pub fn helper", code)
        self.assertIn("helper", ignored)


class GoLexerTest(unittest.TestCase):
    def test_raw_string_template_funcs_are_ignored(self):
        text = (
            "func Real() {}\n"
            "const tmpl = `func Fake() {}`\n"
            "func Real2() {}\n"
        )
        code = ac.strip_go_code(text)
        self.assertIn("func Real", code)
        self.assertIn("func Real2", code)
        self.assertNotIn("func Fake", code)

    def test_comments_and_interpreted_strings_are_ignored(self):
        text = (
            "// func Commented() {}\n"
            "/* func Blocked() {} */\n"
            'const s = "func InString() {}"\n'
            "func Real() {}\n"
        )
        code = ac.strip_go_code(text)
        self.assertIn("func Real", code)
        self.assertNotIn("func Commented", code)
        self.assertNotIn("func Blocked", code)
        self.assertNotIn("func InString", code)

    def test_rune_literals(self):
        text = "func f() { let q = '\"'; let b = '`' }\nfunc Real() {}\n"
        code = ac.strip_go_code(text)
        self.assertIn("func Real", code)


class ClassifyTest(unittest.TestCase):
    GO = {
        "internal/pkg": {
            "package": "pkg",
            "fns": {"GoName", "Other", "Shared"},
            "all_fns": {"GoName", "Other", "Shared", "hidden"},
            "types": set(),
        }
    }

    def test_name_match(self):
        category, _ = ac.classify("m", "go_name", ["internal/pkg"], ac.MAPPED, self.GO)
        self.assertEqual(category, "name")

    def test_no_match_is_gap(self):
        category, _ = ac.classify("m", "missing", ["internal/pkg"], ac.MAPPED, self.GO)
        self.assertEqual(category, "gap")

    def test_semantic_alias_matches_exported_or_hidden(self):
        with mock.patch.dict(ac.SEMANTIC_ALIASES, {"m": {"fn": ("internal/pkg", "hidden", "r")}}, clear=False):
            category, detail = ac.classify("m", "fn", ["internal/pkg"], ac.MAPPED, self.GO)
        self.assertEqual(category, "semantic")
        self.assertIn("internal/pkg.hidden", detail)

    def test_stale_alias_is_gap(self):
        with mock.patch.dict(ac.SEMANTIC_ALIASES, {"m": {"fn": ("internal/pkg", "gone", "r")}}, clear=False):
            category, detail = ac.classify("m", "fn", ["internal/pkg"], ac.MAPPED, self.GO)
        self.assertEqual(category, "gap")
        self.assertIn("语义目标不存在", detail)

    def test_name_exclusion_is_gap(self):
        with mock.patch.dict(ac.NAME_EXCLUSIONS, {"m": {"shared": "different"}}, clear=False):
            category, _ = ac.classify("m", "shared", ["internal/pkg"], ac.MAPPED, self.GO)
        self.assertEqual(category, "gap")

    def test_adapted_module(self):
        category, _ = ac.classify("m", "anything", [], ac.ADAPTED, self.GO)
        self.assertEqual(category, "adapted")

    def test_adapted_function(self):
        with mock.patch.dict(ac.ADAPTED_FUNCTIONS, {"m": {"fn": "design"}}, clear=False):
            category, detail = ac.classify("m", "fn", [], ac.MAPPED, self.GO)
        self.assertEqual(category, "adapted")
        self.assertEqual(detail, "design")

    def test_internal_helper(self):
        with mock.patch.dict(ac.INTERNAL_HELPERS, {"m": {"fn": "helper"}}, clear=False):
            category, detail = ac.classify("m", "fn", [], ac.MAPPED, self.GO)
        self.assertEqual(category, "internal")
        self.assertEqual(detail, "helper")

    def test_not_applicable(self):
        category, _ = ac.classify("m", "fn", [], ac.NA, self.GO)
        self.assertEqual(category, "not_applicable")

    def test_unimplemented_is_gap(self):
        category, detail = ac.classify("m", "fn", [], ac.UNIMPLEMENTED, self.GO)
        self.assertEqual(category, "gap")
        self.assertIn("未实现", detail)


class AliasTableTest(unittest.TestCase):
    def test_every_semantic_alias_target_exists(self):
        go, _ = ac.go_packages()
        if not go:
            self.skipTest("no internal/ packages")
        stale = []
        for module, aliases in ac.SEMANTIC_ALIASES.items():
            for fn, (pkg, symbol, _) in aliases.items():
                if not ac._go_symbol(go, pkg, symbol):
                    stale.append(f"{module}::{fn} -> {pkg}.{symbol}")
        self.assertEqual(stale, [], "stale semantic aliases: " + ", ".join(stale))

    def test_alias_modules_are_mapped(self):
        for module in ac.SEMANTIC_ALIASES:
            _, _, status = ac.mapping_for(module)
            self.assertEqual(status, ac.MAPPED, module)


class RepositoryTest(unittest.TestCase):
    def setUp(self):
        if not ac.RUST_SRC.is_dir():
            self.skipTest("parent rust-anything/src is absent")

    def test_categories_sum_to_visible_functions(self):
        data = ac.build_data()
        self.assertEqual(sum(data["totals"].values()), data["summary"]["rust_fns"])
        self.assertEqual(data["summary"]["stale_aliases"], 0)
        self.assertEqual(data["unmapped_modules"], [])

    def test_generated_snippets_are_not_public_functions(self):
        rust, _, generated = ac.rust_modules()
        generated_names = {(module, name) for module, name, _ in generated}
        # These are template code inside raw strings, not bridge API.
        self.assertIn(("wire", "bool"), generated_names)
        self.assertIn(("front_door", "run"), generated_names)
        self.assertNotIn("bool", rust.get("wire", {"fns": set()})["fns"])
        self.assertNotIn("run", rust.get("front_door", {"fns": set()})["fns"])

    def test_test_only_module_is_not_in_contract(self):
        rust, test_items, _ = ac.rust_modules()
        self.assertNotIn("js_number", rust)
        self.assertIn(("js_number", "number_to_string", "#[cfg(test)] 模块"), test_items)

    def test_no_name_only_false_positive_for_known_pairs(self):
        data = ac.build_data()
        rows = {row["module"]: row for row in data["modules"]}
        # Name-excluded pairs must not be counted as name matches. `pin::set` is
        # an explicit design difference, not a name match. `capture` is now a real
        # name match: Go runs the test command and captures its calls, with the
        # literal harvester kept only as a no-command fallback.
        self.assertIn("set", ac.ADAPTED_FUNCTIONS["pin"])
        self.assertNotIn("set", rows["pin"]["gaps"])
        self.assertNotIn("capture", rows["from_tests"]["gaps"])
        # A JSDoc parser is now a real semantic target, not the language dispatcher.
        self.assertEqual(ac.SEMANTIC_ALIASES["ts/jsdoc"]["parse"][1], "ParseJSDoc")
        self.assertNotIn("parse", rows["ts/jsdoc"]["gaps"])

    def test_non_current_language_plugins_are_not_gaps(self):
        data = ac.build_data()
        rows = {row["module"]: row for row in data["modules"]}
        for module in ["lang/c", "lang/kotlin", "lang/php", "lang/powershell"]:
            self.assertEqual(rows[module]["status"], ac.NA, module)
            self.assertEqual(rows[module]["counts"]["gap"], 0, module)
            self.assertEqual(rows[module]["counts"]["not_applicable"], rows[module]["fns"], module)
        # C# is a supported source language now; its plugin is adapted, not absent.
        self.assertEqual(rows["lang/csharp"]["status"], ac.ADAPTED)
        self.assertEqual(rows["lang/csharp"]["counts"]["gap"], 0)

    def test_ts_internal_functions_have_real_targets(self):
        data = ac.build_data()
        rows = {row["module"]: row for row in data["modules"]}
        for module in [
            "ts", "ts/deps", "ts/discover", "ts/exports", "ts/jsdoc",
            "ts/scan", "ts/shape", "ts/tsconfig",
        ]:
            self.assertEqual(rows[module]["status"], ac.MAPPED, module)
            self.assertEqual(rows[module]["counts"]["gap"], 0, module)

    def test_per_function_na_is_surfaced(self):
        data = ac.build_data()
        text = ac.build_markdown(data)
        rows = {row["module"]: row for row in data["modules"]}
        for module, entries in ac.NOT_APPLICABLE_FUNCTIONS.items():
            for fn in entries:
                self.assertNotIn(fn, rows[module]["gaps"], f"{module}::{fn}")
                self.assertIn(f"`{module}::{fn}`", text)

    def test_support_tables_reference_real_functions(self):
        rust, _, _ = ac.rust_modules()
        tables = {
            "SEMANTIC_ALIASES": ac.SEMANTIC_ALIASES,
            "INTERNAL_HELPERS": ac.INTERNAL_HELPERS,
            "ADAPTED_FUNCTIONS": ac.ADAPTED_FUNCTIONS,
            "NAME_EXCLUSIONS": ac.NAME_EXCLUSIONS,
            "NOT_APPLICABLE_FUNCTIONS": ac.NOT_APPLICABLE_FUNCTIONS,
        }
        stale = []
        for table_name, table in tables.items():
            for module, entries in table.items():
                if module not in rust:
                    stale.append(f"{table_name}: unknown module {module}")
                    continue
                for fn in entries:
                    if fn not in rust[module]["fns"]:
                        stale.append(f"{table_name}: {module}::{fn}")
        self.assertEqual(stale, [], "stale table entries: " + ", ".join(stale))

    def test_every_adapted_function_is_surfaced(self):
        data = ac.build_data()
        text = ac.build_markdown(data)
        for module, entries in ac.ADAPTED_FUNCTIONS.items():
            for fn in entries:
                self.assertIn(f"`{module}::{fn}`", text)

    def test_implemented_recording_and_error_path_functions_are_matched(self):
        data = ac.build_data()
        rows = {row["module"]: row for row in data["modules"]}
        expected = {
            "recording": [
                "apply_known", "coverage_line", "known_diffs", "last_diff",
                "node_coverage", "save_fingerprint", "saved_coverage", "stale", "track",
            ],
            "mismatch": ["annotate", "group_mismatches", "locate_in", "locate_value", "replay_groups"],
            "error_paths": ["checks", "panics", "raises", "recorded_errors"],
            "card": ["fallback_rate", "machine"],
            "bridge": ["from_ts", "lib_name", "resolve_aliases"],
        }
        for module, fns in expected.items():
            self.assertNotEqual(rows[module]["status"], ac.NA, module)
            for fn in fns:
                self.assertNotIn(fn, rows[module]["gaps"], f"{module}::{fn} should not be a gap")

    def test_binding_generators_are_not_applicable_not_matched(self):
        data = ac.build_data()
        rows = {row["module"]: row for row in data["modules"]}
        for module in [
            "codegen_c", "codegen_csharp",
            "codegen_ffi", "codegen_go", "codegen_java", "codegen_kotlin",
            "codegen_php", "codegen_powershell", "codegen_py", "codegen_ruby",
            "codegen_tswire",
        ]:
            self.assertEqual(rows[module]["status"], ac.NA, module)
            self.assertEqual(rows[module]["counts"]["gap"], 0, module)
            self.assertEqual(rows[module]["counts"]["semantic"], 0, module)

    def test_batch_generators_are_adapted_not_na(self):
        # Go 在 bridge 时生成自己的批处理类（BatchSource），能力在，产物不是 Rust 绑定层。
        data = ac.build_data()
        rows = {row["module"]: row for row in data["modules"]}
        for module in ["codegen_batch", "codegen_batch_native"]:
            self.assertEqual(rows[module]["status"], ac.ADAPTED, module)
            self.assertEqual(rows[module]["counts"]["gap"], 0, module)

    def test_error_paths_module_is_mapped(self):
        data = ac.build_data()
        rows = {row["module"]: row for row in data["modules"]}
        self.assertEqual(rows["error_paths"]["status"], ac.MAPPED)
        self.assertEqual(rows["error_paths"]["counts"]["gap"], 0)

    def test_codegen_glue_is_adapted_not_gap(self):
        data = ac.build_data()
        rows = {row["module"]: row for row in data["modules"]}
        for fn in ["all", "guard_cjs", "index_cjs", "is_async", "wire"]:
            self.assertIn(fn, ac.ADAPTED_FUNCTIONS["codegen"])
            self.assertNotIn(fn, rows["codegen"]["gaps"])


if __name__ == "__main__":
    unittest.main()
