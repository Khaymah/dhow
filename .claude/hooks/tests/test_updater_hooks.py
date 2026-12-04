import os
import sys
import unittest

HOOKS = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HOOKS)

from dhow_hooks import edit_rules

UPDATER = "github.com/Khaymah/dhow/internal/updater"


def edit(rel, added, old=""):
    return edit_rules.evaluate(rel=rel, root="/nonexistent", segments=[(added, old)], exists=False, final_content=added)


def imp(path):
    return 'package x\n\nimport "' + path + '"\n'


def block(path):
    return 'package x\n\nimport (\n\t"context"\n\n\t"' + path + '"\n)\n'


class UpdaterStaysOutOfTheServerGraph(unittest.TestCase):
    def test_the_server_layers_never_import_it(self):
        for rel in ("apps/server/internal/App/Run.go", "apps/server/internal/App/UpdateCommand.go",
                    "apps/server/internal/Core/Installer/Install.go", "apps/server/internal/Modules/Updates/Updates.Service.go",
                    "apps/server/internal/Config/Update.go", "apps/server/internal/Core/Updates/Plan.go"):
            for path in (UPDATER, UPDATER + "/sub"):
                reason = edit(rel, imp(path))
                self.assertIsNotNone(reason, rel)
                self.assertIn("import graph of the server mode", reason)

    def test_a_grouped_import_is_caught_too(self):
        self.assertIn("import graph", edit("apps/server/internal/App/Run.go", block(UPDATER)))

    def test_other_apps_and_shared_packages_never_import_it(self):
        for rel in ("apps/runner/internal/App/App.go", "apps/cli/internal/App/App.go", "internal/installer/plan.go",
                    "internal/updatefeed/client.go", "apps/server/cmd/other/main.go"):
            self.assertIn("import graph", edit(rel, imp(UPDATER)), rel)

    def test_tests_are_held_to_the_same_rule(self):
        self.assertIn("import graph", edit("apps/server/internal/App/Run_test.go", imp(UPDATER)))

    def test_the_updater_and_the_command_wiring_may_import_it(self):
        self.assertIsNone(edit("internal/updater/engine_test.go", imp(UPDATER)))
        self.assertIsNone(edit("apps/server/cmd/dhow-server/update.go", imp(UPDATER)))
        self.assertIsNone(edit("apps/server/cmd/dhow-server/update_test.go", block(UPDATER)))

    def test_a_package_with_a_similar_name_is_not_caught(self):
        self.assertIsNone(edit("apps/server/internal/App/Run.go", imp("github.com/Khaymah/dhow/internal/updatefeed")))
        self.assertIsNone(edit("apps/server/internal/App/Run.go", imp("github.com/Khaymah/dhow/internal/updaterx")))

    def test_an_import_that_was_already_there_is_not_reported_again(self):
        self.assertIsNone(edit("apps/server/internal/App/Run.go", imp(UPDATER), old=imp(UPDATER)))


if __name__ == "__main__":
    unittest.main()
