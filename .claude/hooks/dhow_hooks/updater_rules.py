import re

from .common import new_lines

UPDATER_IMPORT = re.compile(r'["`]github\.com/Khaymah/dhow/internal/updater(/[^"`]*)?["`]')
UPDATER_HOME = "internal/updater/"
UPDATER_IMPORTERS = ("apps/server/cmd/dhow-server/",)


def check_updater_imports(rel, added, old, **_):
    if not rel.endswith(".go") or rel.startswith(UPDATER_HOME) or rel.startswith(UPDATER_IMPORTERS):
        return None
    for line in new_lines(added, old):
        if UPDATER_IMPORT.search(line):
            return (f"{rel}: internal/updater is the helper that runs as root and swaps the binary, so it stays out of the "
                    "import graph of the server mode. Only apps/server/cmd/dhow-server wires it (update.go), and "
                    "apps/server/internal/App/UpdateCommand.go only parses the arguments (Plan/ADR/0143).")
    return None
