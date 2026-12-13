# Entity type -> class chain (the type's class, then its superclasses up to Entity), from the
# server classes: EntityTypes' generic field signatures name each type's class; javap gives the
# superclasses. Keys are lower case simple names ("display$textdisplay"), as in ed.py.
import json, re, subprocess, sys
root = sys.argv[1]
out = subprocess.run(["javap", "-p", "-cp", root, "net.minecraft.world.entity.EntityTypes"], capture_output=True, text=True).stdout
types = {}
for cls, name in re.findall(r"public static final net\.minecraft\.world\.entity\.EntityType<([\w.$]+)> (\w+);", out):
    types["minecraft:" + name.lower()] = cls
supers = {}
def sup(classes):
    todo = [c for c in classes if c not in supers]
    for i in range(0, len(todo), 200):
        o = subprocess.run(["javap", "-cp", root] + todo[i:i+200], capture_output=True, text=True).stdout
        for m in re.finditer(r"^(?:[\w-]+ )*class ([\w.$]+)(?:<[^>]*(?:<[^>]*>[^>]*)*>)? extends ([\w.$]+)", o, re.M):
            supers[m.group(1)] = m.group(2)
        for c in todo[i:i+200]:
            supers.setdefault(c, "")
frontier = set(types.values())
while frontier:
    sup(sorted(frontier))
    frontier = {s for c in frontier if (s := supers.get(c)) and s.startswith("net.minecraft") and s not in supers}
res = {}
for t, c in sorted(types.items()):
    chain = []
    while c and c.startswith("net.minecraft"):
        chain.append(c.split(".")[-1].lower())
        c = supers.get(c, "")
    if chain[-1] != "entity":
        sys.exit(f"{t}: chain ends at {chain[-1]}")
    res[t] = chain
json.dump(res, sys.stdout, indent=0)
