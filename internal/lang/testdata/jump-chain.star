def main(ctx):
    vm = host("vm", address = "10.0.0.20", jump = "web-00")
    ct = host("ct", address = "10.60.1.10", jump = vm)
    return [vm.jump, ct.jump, host("direct").jump]
