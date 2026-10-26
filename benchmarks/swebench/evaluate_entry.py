"""Run the pinned evaluator so the files it copies into Linux containers are written with LF."""

import pathlib
import runpy
import sys


def force_lf():
    """The evaluator writes patch.diff and eval.sh with Path.write_text; Windows would add CR."""
    original = pathlib.Path.write_text

    def write_lf(self, data, encoding=None, errors=None, newline=None):
        return original(self, data, encoding, errors, newline='\n')

    pathlib.Path.write_text = write_lf


if __name__ == '__main__':
    if not sys.flags.utf8_mode:  # the evaluator reads and writes text without naming an encoding
        sys.exit('Run the evaluator with python -X utf8 so grading data stays UTF-8 on every host')
    force_lf()
    sys.argv[0] = 'swebench.harness.run_evaluation'
    runpy.run_module('swebench.harness.run_evaluation', run_name='__main__', alter_sys=True)
