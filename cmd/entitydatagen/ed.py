# Entity data indexes per class from bytecode: index = defineIds in superclasses + order in <clinit>.
import os, re, subprocess, sys, json
root = sys.argv[1]
files = []
for d, _, fs in os.walk(root):
    for f in fs:
        if f.endswith(".class"):
            p = os.path.join(d, f)
            if b"SynchedEntityData" in open(p, "rb").read() or "/world/entity/" in p:
                files.append(p)
supers, defs = {}, {}
B = 200
for i in range(0, len(files), B):
    out = subprocess.run(["javap", "-c", "-p", "-cp", root] + [os.path.relpath(f, root)[:-6].replace("/", ".") for f in files[i:i+B]], capture_output=True, text=True).stdout
    cur = None; inclinit = False; last_ser = None
    for line in out.splitlines():
        m = re.match(r"^(?:public |private |protected |abstract |final |static |sealed |non-sealed )*(?:class|interface|enum|record) (\S+)(?: extends (\S+))?", line)
        if m and not line.startswith(" "):
            cur = m.group(1).split("<")[0]; supers[cur] = (m.group(2) or "").split("<")[0]; defs.setdefault(cur, []); inclinit = False; continue
        if line.strip().startswith("static {}"):
            inclinit = True; continue
        if not inclinit: continue
        m = re.search(r"getstatic.*// Field net/minecraft/network/syncher/EntityDataSerializers\.(\w+)", line)
        if m: last_ser = m.group(1); continue
        if "SynchedEntityData.defineId" in line:
            pending = last_ser; continue
        m = re.search(r"putstatic.*// Field (\w+):Lnet/minecraft/network/syncher/EntityDataAccessor;", line)
        if m and cur is not None:
            defs[cur].append((m.group(1), pending if 'pending' in dir() else last_ser))
def count(c):
    n = 0
    while c:
        n += len(defs.get(c, [])); c = supers.get(c)
    return n
res = {}
for c, ds in defs.items():
    if not ds: continue
    base = count(supers.get(c))
    res[c.split(".")[-1].lower()] = {"class": c, "fields": [[f, s, base + i] for i, (f, s) in enumerate(ds)]}
json.dump(res, sys.stdout, indent=0)
