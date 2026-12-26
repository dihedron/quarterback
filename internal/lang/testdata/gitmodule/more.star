load("@op//t", "t")

def x(h):
    t.cp(h, src = "app/files/a")
    t.cp(h, src = "app/files/missing")
    t.cp(h, src = "../main_test.star")
