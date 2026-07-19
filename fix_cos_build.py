import os, subprocess

root=os.getcwd()

print("[FIX] scanning Go imports")

for dp,_,files in os.walk(root):
    for f in files:
        if f.endswith(".go"):
            p=os.path.join(dp,f)
            try:
                s=open(p).read()
                s=s.replace("cos-cybersecurity/","COS-Cybersecurity/")
                open(p,"w").write(s)
            except:
                pass

print("[FIX] go mod tidy")
subprocess.run(["go","mod","tidy"],cwd=root)

print("[DONE] Go repair complete")
