#!/usr/bin/env python3
# arg_order.py DIR...: calls with two or more arguments that build IR.
# C++ leaves the order in which the arguments of one call are evaluated to
# the compiler (GCC goes right to left, clang left to right), so
# b.CreateOr(b.CreateICmpULE(a, b), b.CreateICmpULE(c, d)) or
# Op::create(b, loc, bytes(len), bytes(cap)) emit the instructions in another
# order, and the backend's output depends on the compiler that built it (the
# dist build used GCC: backend/test/go/bool-pack.mlir failed there).
# An argument builds IR when it calls ::create(, .Create*(, create<...>(, or
# a local lambda or a function or method of the same file whose body does
# (helpers such as icmp, call, condValue): a helper counts when its body
# builds IR directly or calls another helper that does. A braced list {a, b} is evaluated in order,
# so it counts as one argument. Prints each call found and a summary line.
import os, re, sys

CREATE = re.compile(r'(::create\s*$|\.Create[A-Z]\w*\s*$|\bcreate<[^;()]*>\s*$)')
LAMBDA = re.compile(r'auto\s+(\w+)\s*=\s*\[[^\]]*\]\s*\([^)]*\)[^{;]*\{')
BUILDS = re.compile(r'::create\s*\(|\.Create[A-Z]\w*\s*\(|\bcreate<')


def strip(src):
    src = re.sub(r'//[^\n]*', lambda m: ' ' * len(m.group()), src)
    src = re.sub(r'/\*.*?\*/', lambda m: re.sub(r'[^\n]', ' ', m.group()), src, flags=re.S)
    src = re.sub(r'"(?:\\.|[^"\\\n])*"', lambda m: '"' + ' ' * (len(m.group()) - 2) + '"', src)
    src = re.sub(r"'(?:\\.|[^'\\\n])'", lambda m: "'" + ' ' * (len(m.group()) - 2) + "'", src)
    return src


# A function or method definition: a name, a parameter list, maybe const,
# override, noexcept or a trailing return type, then its body. Control
# statements (if, for, while, switch, catch) are not definitions.
FUNC = re.compile(r'\b([A-Za-z_]\w*)\s*\(([^;{}()]|\([^;{}()]*\))*\)\s*(?:const\s*)?(?:override\s*)?(?:noexcept\s*)?(?:->\s*[\w:<>,\s*&]+?\s*)?\{')
NOTFUNC = {'if', 'for', 'while', 'switch', 'catch', 'return', 'sizeof', 'decltype', 'alignof'}


def body(src, start):
    i, d = start, 1
    while i < len(src) and d:
        d += {'{': 1, '}': -1}.get(src[i], 0)
        i += 1
    return src[start:i]


def lambdas(src):
    defs = {}
    for m in LAMBDA.finditer(src):
        defs.setdefault(m.group(1), []).append(body(src, m.end()))
    for m in FUNC.finditer(src):
        if m.group(1) not in NOTFUNC:
            defs.setdefault(m.group(1), []).append(body(src, m.end()))
    names = {n for n, bs in defs.items() if any(BUILDS.search(b) for b in bs)}
    while True:  # helpers that call helpers that build
        call = re.compile(r'(?:^|[^\w.>:])(' + '|'.join(sorted(names)) + r')\s*\(') if names else None
        more = {n for n, bs in defs.items() if n not in names and call and any(call.search(b) for b in bs)}
        if not more:
            return names
        names |= more


def scan(src):
    src = strip(src)
    names = lambdas(src)
    lam = re.compile(r'(?:^|[^\w.>:])(' + '|'.join(sorted(names)) + r')\s*$') if names else None
    hits, stack = [], []  # frame: [kind, start, n, deep]
    for i, ch in enumerate(src):
        if ch in '({':
            before = src[max(0, i - 160):i]
            builds = ch == '(' and bool(CREATE.search(before) or (lam and lam.search(before)))
            if builds:
                for fr in stack:
                    fr[3] = True
            stack.append([ch, i, 0, False, builds])
        elif ch == ',' and stack and stack[-1][0] == '(':
            fr = stack[-1]
            fr[2] += fr[3]
            fr[3] = False
        elif ch in ')}' and stack:
            fr = stack.pop()
            if fr[0] == '(':
                fr[2] += fr[3]
                if fr[2] >= 2:
                    hits.append(fr[1])
            if stack and (fr[4] or fr[3]):
                stack[-1][3] = True
    return hits


bad = 0
for d in sys.argv[1:]:
    for dp, _, fs in sorted(os.walk(d)):
        for f in sorted(fs):
            if not f.endswith(('.cpp', '.h')):
                continue
            p = os.path.join(dp, f)
            src = open(p, errors='replace').read()
            for at in scan(src):
                line = src.count('\n', 0, at) + 1
                print('%s:%d: arguments that build IR in one call: %s' % (os.path.relpath(p, d), line, src[src.rfind('\n', 0, at) + 1:src.find('\n', at)].strip()))
                bad += 1
print('arg-order: %d calls' % bad)
