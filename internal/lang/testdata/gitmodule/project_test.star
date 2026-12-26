load("@op//t", "t")

def test_x(ctx):
    mock.op("t.cp")
    t.cp(host("w1"), src = "lib/b.star")
    assert.eq(mock.calls("t.cp")[0].args["src"], "lib/b.star")
