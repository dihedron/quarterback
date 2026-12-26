load("@git//github.com/o/lib:app/main.star@v1", "deploy")
load("@git//github.com/o/lib:app/more.star@v1", "x")

def main(ctx):
    deploy(host("w1"), "app/files/a")
