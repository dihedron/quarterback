"""The soak's own course test, run each iteration (§3, step 3)."""

load("//chaos.star", chaos = "main")

def test_chaos_refuses_an_unknown_action(ctx):
    assert.fails(lambda: chaos(struct(params = struct(drift = ["soak-a-0:explode"]), fleet = struct(all = lambda: [host("soak-a-0")]))), "unknown action")

def test_chaos_drifts(ctx):
    mock.op("file.absent", changed = True)
    mock.op("service.service", changed = True)
    done = chaos(struct(params = struct(drift = ["soak-a-0:rm", "soak-d-1:stop"]), fleet = struct(all = lambda: [host("soak-a-0"), host("soak-d-1")])))
    assert.eq(done, ["soak-a-0:rm", "soak-d-1:stop"])
    assert.eq([c.host for c in mock.calls("service.service")], ["soak-d-1"])
