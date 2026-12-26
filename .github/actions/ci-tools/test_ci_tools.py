#!/usr/bin/env python3
"""DavyFlix: run this fork's CI helper tests under upstream's current file name.

The CI workflow comes from Silo-Server/silo-server@main, which calls
test_ci_tools.py; this fork's tests are in test_select_jobs.py.
"""

from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
sys.dont_write_bytecode = True

from test_select_jobs import *  # noqa: E402,F403

if __name__ == "__main__":
    unittest.main()
