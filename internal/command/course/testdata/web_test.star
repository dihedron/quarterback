load("//web.star", "deploy")
load("@op//service", "service")
load("@op//local", "local")

def test_deploy_installs_then_restarts(ctx):
    web = [host("web1"), host("web2")]
    mock.op("pkg.package", returns = {"version": "1.25.3"}, changed = True)
    mock.op("service.restart")
    deploy(ctx, web)
    assert.eq(len(mock.calls("pkg.package")), 2)
    assert.eq(mock.calls("service.restart")[0].host, "web1")

def test_deploy_stops_on_a_failed_install(ctx):
    mock.op("pkg.package", fails = "precondition", message = "no repository")
    mock.op("service.restart")
    print("before")
    assert.fails(lambda: deploy(ctx, [host("web1")]), "no repository")
    assert.eq(mock.calls("service.restart"), [])

def test_waits_and_retries_at_once(ctx):
    wait_for(host("web1"))
    mock.op("service.restart", fails = "unreachable")
    r = attempt(retry, lambda: service.restart(host("web1"), name = "nginx"), attempts = 3, delay = "1h")
    assert.eq(r.ok, False)
    assert.eq(len(mock.calls("service.restart")), 3)

def test_reads_the_project(ctx):
    assert.eq(local.read(src = "lib/hello.txt").out.content, "hello {{.who}}\n")
    assert.eq(template.render(local.read(src = "lib/hello.txt").out.content, who = "web1"), "hello web1\n")
    assert.fails(lambda: local.read(src = "../outside.txt"))
    mock.op("local.read", returns = {"content": "mocked"})
    assert.eq(local.read(src = "lib/hello.txt").out.content, "mocked")
    assert.eq(len(mock.calls("local.read")), 4)
