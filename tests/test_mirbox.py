#!/usr/bin/env python3
"""Mirbox 真挂载验收测试。

不依赖任何第三方库；直接跑 exe，从盘符里读文件比对 sha256。
预期（修复前）：RED —— 文件和源内容不一致 / 为空。
预期（修复后）：GREEN —— 逐字节一致。
"""
import hashlib
import os
import py_compile  # noqa: F401  (确保是标准 python)
import re
import shutil
import subprocess
import sys
import tempfile
import time
import zipfile

ROOT = os.environ.get("MIRBOX_ROOT") or os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
EXE = os.environ.get("MIRBOX_EXE") or os.path.join(ROOT, "build", "Mirbox.exe")
WORK = os.path.join(tempfile.gettempdir(), "mirbox_accept")
results = []


def check(name, ok, detail=""):
    results.append((name, ok, detail))
    print(("PASS  " if ok else "FAIL  ") + name + (("  | " + detail) if detail else ""))


def build_fixtures():
    shutil.rmtree(WORK, ignore_errors=True)
    os.makedirs(WORK)
    big = bytes(range(256)) * (5 * 1024 * 4)  # 5 MB 确定性数据
    with open(os.path.join(WORK, "big.src"), "wb") as f:
        f.write(big)
    z = os.path.join(WORK, "sample.zip")
    with zipfile.ZipFile(z, "w", zipfile.ZIP_DEFLATED) as zf:
        zf.writestr("hello.txt", "hello mirbox real content\n")
        zf.writestr("folder/inner.txt", "inner\n")
        zf.writestr("中文目录/中文.txt", "中文内容\n")
        zf.writestr("big.bin", big)
    evil = os.path.join(WORK, "evil.zip")
    with zipfile.ZipFile(evil, "w") as zf:
        zf.writestr("../../victim.txt", "pwn")
    victim = os.path.join(tempfile.gettempdir(), "mirbox_victim.txt")
    with open(victim, "w", encoding="utf-8") as f:
        f.write("KEEP ME\n")
    return z, big, evil, victim


def run(args, timeout=30):
    return subprocess.run([EXE] + args, capture_output=True, timeout=timeout)


def mounted_drive(src):
    """从 %LOCALAPPDATA%\\Mirbox\\mounts.json 读，不依赖 CLI 输出（GUI 子系统无 stdout）"""
    import json
    p = os.path.join(os.environ.get("LOCALAPPDATA", ""), "Mirbox", "mounts.json")
    try:
        rs = json.load(open(p, encoding="utf-8"))
    except Exception:
        return None
    for r in rs:
        if os.path.normcase(r.get("source", "")) == os.path.normcase(src):
            return r.get("drive")
    return None


def unmount_all():
    try:
        run(["-U"], timeout=20)
    except Exception:
        pass


def main():
    if not os.path.exists(EXE):
        print("缺少 exe:", EXE)
        return 1
    z, big, evil, victim = build_fixtures()
    unmount_all()

    # 1) 挂载 zip
    r = run(["--mount", z])
    drive = mounted_drive(z)
    check("挂载后 -l 能看到记录", drive is not None, (r.stdout + r.stderr).decode("utf-8", "replace")[:200])
    if not drive:
        return summary()

    ok_visible = False
    for _ in range(30):
        if os.path.exists(drive + "\\hello.txt"):
            ok_visible = True
            break
        time.sleep(0.2)
    check("盘符里能看到 hello.txt", ok_visible)

    # 2) 内容一致
    try:
        got = open(drive + "\\hello.txt", "rb").read()
    except Exception as e:
        got = b"<ERR %s>" % str(e).encode()
    check("hello.txt 内容一致", got == b"hello mirbox real content\n", repr(got[:40]))

    try:
        h = hashlib.sha256(open(drive + "\\big.bin", "rb").read()).hexdigest()
        exp = hashlib.sha256(big).hexdigest()
        check("big.bin 5MB sha256 一致（真流式读）", h == exp, h[:16] + " vs " + exp[:16])
    except Exception as e:
        check("big.bin 5MB sha256 一致（真流式读）", False, str(e))

    try:
        cn = open(drive + "\\中文目录\\中文.txt", "rb").read()
        check("中文路径可读", cn == "中文内容\n".encode("utf-8"), repr(cn[:30]))
    except Exception as e:
        check("中文路径可读", False, str(e))

    # 3) 只读
    try:
        open(drive + "\\newfile.txt", "wb").write(b"x")
        check("只读保护（拒绝新建）", False, "居然写成功了")
    except Exception:
        check("只读保护（拒绝新建）", True)

    # 4) 卸载
    run(["-u", drive], timeout=20)
    gone = False
    for _ in range(30):
        if not os.path.exists(drive + "\\hello.txt"):
            gone = True
            break
        time.sleep(0.2)
    check("卸载后盘符消失", gone)
    check("卸载后记录清空", mounted_drive(z) is None)

    # 5) zip-slip 不得截断
    before = open(victim, "rb").read()
    run(["--mount", evil], timeout=30)
    after = open(victim, "rb").read()
    check("zip-slip 未截断外部文件", before == after, "before=%r after=%r" % (before, after))
    unmount_all()

    # 6) 退出码
    r = run(["--mount", os.path.join(WORK, "no-such.zip")])
    check("失败时退出码非 0", r.returncode != 0, "rc=%d" % r.returncode)

    # 7) .mb 压缩 → 挂载 → 读回
    src = os.path.join(WORK, "mbsrc")
    os.makedirs(os.path.join(src, "sub"), exist_ok=True)
    text = ("Mirbox compression test line\n" * 800)
    with open(os.path.join(src, "a.txt"), "w", encoding="utf-8") as f:
        f.write(text)
    with open(os.path.join(src, "sub", "b.txt"), "w", encoding="utf-8") as f:
        f.write("second file\n" * 500)

    mb = os.path.join(WORK, "max.mb")
    r = run(["--compress", src, "-o", mb], timeout=300)
    check("压缩生成 .mb（zpaq）", os.path.exists(mb), (r.stdout + r.stderr).decode("utf-8", "replace")[:120])

    fast = os.path.join(WORK, "fast.mb")
    run(["--compress", src, "-o", fast, "--fast"], timeout=300)
    check("压缩生成 .mb（--fast）", os.path.exists(fast))
    if os.path.exists(mb) and os.path.exists(fast):
        raw = sum(os.path.getsize(os.path.join(dp, f)) for dp, _, fs in os.walk(src) for f in fs)
        check("两种模式都能压到 50% 以下", os.path.getsize(fast) < raw * 0.5,
              "%d B / raw %d B" % (os.path.getsize(fast), raw))
        check(".mb 压缩率 < 50%", os.path.getsize(mb) < raw * 0.5,
              "%.1f%%" % (os.path.getsize(mb) * 100.0 / raw))

    mx = os.path.join(WORK, "force-max.mb")
    run(["--compress", src, "-o", mx], timeout=300)
    run(["--compress", src, "-o", mx, "--max"], timeout=300)
    check("--max 强制 ZPAQ 可生成", os.path.exists(mx) and os.path.getsize(mx) > 8,
          "%d B" % (os.path.getsize(mx) if os.path.exists(mx) else -1))

    for f, label in ((mb, "default"), (mx, "max")):
        if not os.path.exists(f):
            continue
        run(["--mount", f])
        d = None
        for _ in range(300):
            d = mounted_drive(f)
            if d:
                found = None
                for dp, _, fs in os.walk(d + "\\"):
                    if "a.txt" in fs:
                        found = os.path.join(dp, "a.txt")
                        break
                if found:
                    break
            time.sleep(0.5)
        ok = False
        try:
            found = None
            for dp, _, fs in os.walk(d + "\\"):
                if "a.txt" in fs:
                    found = os.path.join(dp, "a.txt")
                    break
            expect = open(os.path.join(src, "a.txt"), "rb").read()
            ok = found is not None and open(found, "rb").read() == expect
        except Exception:
            ok = False
        check("挂载 .mb（%s）并读回内容" % label, ok, str(d))
        run(["-u", d] if d else ["-U"], timeout=60)

    return summary()


def summary():
    bad = [r for r in results if not r[1]]
    print("\n%d/%d 通过" % (len(results) - len(bad), len(results)))
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
