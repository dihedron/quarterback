load("@git//github.com/o/lib:app/main.star@v1", "deploy", "escape", "who")

# // inside the module is the module's tree; src is rewritten to it.
def test_files(ctx):
    assert.eq(who, "module")
    mock.op("t.cp")
    deploy(host("w1"), "app/files/a")
    assert.eq(mock.calls("t.cp")[0].args["src"], "GITDIR/app/files/a")

def test_escape(ctx):
    mock.op("t.cp")
    escape(host("w1"))
