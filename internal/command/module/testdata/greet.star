REQUIRES = requires(sidera = "[0.1.0,)")

load("@op//local", "local")
load("//greet/words.star", "word")

TOOLS = tools(required = ["curl"], provides = provides(packages = ["p*"]))

def greet(who):
    return word + " " + who + ", " + local.read(src = "greet/files/tail.txt").out.content
