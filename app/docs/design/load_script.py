"""Load a script of this folder that has no `.py` in its name. `load_module()` did it before, and Python 3.15 has no `load_module()`."""

import sys
from importlib.machinery import SourceFileLoader
from importlib.util import module_from_spec, spec_from_loader
from pathlib import Path
from types import ModuleType


def load(name: str, path: Path) -> ModuleType:
    loader = SourceFileLoader(name, str(path))
    # As `load_module()`: a second load runs the script again in the module that is there.
    module = sys.modules.get(name) or module_from_spec(spec_from_loader(name, loader))
    sys.modules[name] = module
    loader.exec_module(module)
    return module
