---
summary: Symlink walkers must classify the resolved target as a directory before applying file-target containment failures.
---

## Observation

A source walker correctly avoided traversing directory symlinks, but a symlink named with a source extension (for example, `linked.go`) was first treated as a file candidate. When that link pointed to an external directory, containment validation incorrectly produced a blocking file-symlink error.

## Root cause

The implementation classified candidates from the lexical entry name and checked target containment before inspecting the resolved target kind. `DirEntry.IsDir` is false for a symlink itself, regardless of whether its target is a directory.

## Validation

A regression fixture used a directory symlink whose lexical name ended in `.go`. The fix resolves the link, stats the target, excludes directory targets without traversal, and only then applies root containment to file targets.

## Reusable lesson

For walkers with different directory-link and file-link policies, resolve symlinks and classify the target kind before file-only safety checks. Test directory symlinks with filenames that match the source-extension filter so lexical-name shortcuts cannot hide the branch.
