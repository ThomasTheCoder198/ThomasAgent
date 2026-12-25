import os
import subprocess
import sys

import pytest

from thomas_ragx.platform.litellm_policy import LOCAL_COST_MAP_ENV

# Runs in a fresh interpreter: stops at the first `import litellm` and prints what the variable was then, so
# nothing is downloaded and an already imported LiteLLM cannot hide a wrong order.
PROBE = f"""
import importlib.abc, os, sys

class StopAtLiteLLM(importlib.abc.MetaPathFinder):
    def find_spec(self, name, path=None, target=None):
        if name == "litellm":
            print(os.environ.get("{LOCAL_COST_MAP_ENV}"), flush=True)
            os._exit(0)

sys.meta_path.insert(0, StopAtLiteLLM())
import importlib
importlib.import_module(sys.argv[1])
"""


@pytest.mark.parametrize("module", ["thomas_ragx.cli", "thomas_ragx.api.app", "thomas_ragx.worker.run"])
def test_the_policy_is_applied_before_litellm_is_imported(module: str) -> None:
    environ = {name: value for name, value in os.environ.items() if name != LOCAL_COST_MAP_ENV}
    probe = subprocess.run(  # noqa: S603 - fixed code and module names, no outside input.
        [sys.executable, "-c", PROBE, module], env=environ, capture_output=True, text=True, check=True
    )
    assert probe.stdout.strip() == "True"
