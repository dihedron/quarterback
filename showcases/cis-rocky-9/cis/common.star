"""What the sections share: files owned by root, and drop-in settings."""

load("@op//cmd", "cmd")
load("@op//file", "file")

TOOLS = tools(
    required = ["systemctl"],
)

def put(h, path, data, mode = "0644"):
    """Writes a file of root; true if it changed."""
    return file.content(h, path = path, data = data, mode = mode, owner = "root", group = "root", _become = True).changed

def directory(h, path, mode = "0755"):
    return file.directory(h, path = path, mode = mode, owner = "root", group = "root", _become = True).changed

def masked(h, unit):
    """Stops a unit and keeps anything from starting it."""
    cmd.ensure(
        h,
        check = '[ "$(systemctl is-enabled "$1" 2>/dev/null)" = masked ]',
        script = 'systemctl disable --now "$1"; systemctl mask "$1"',
        args = [unit],
        _become = True,
        _name = "mask " + unit,
    )

def conf(title, lines):
    """The text of a settings file, with the heading all of them have."""
    return "\n".join(["# CIS Rocky Linux 9: " + title + ". Managed by sidera."] + lines) + "\n"

def settings(values, sep = " "):
    return ["%s%s%s" % (k, sep, v) for k, v in values.items()]
