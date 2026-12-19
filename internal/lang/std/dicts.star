"""Helpers for dicts: load("@std//dicts.star", "merge", "pick")."""

def merge(*dicts):
    """Returns a new dict with the entries of dicts, later ones winning."""
    out = {}
    for d in dicts:
        out.update(d)
    return out

def pick(d, keys):
    """Returns a new dict with only the given keys of d that it has."""
    return {k: d[k] for k in keys if k in d}
