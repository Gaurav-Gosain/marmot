// Cases for arg_order.py (arg-order.mlir): helpers that build IR count
// like ::create, whether they are methods, free functions or lambdas, and
// also when they build only through another helper.
struct Lower {
  Value icmp(Loc loc, Pred p, Value a, Value b) { return ICmpOp::create(b, loc, p, a, b); }
  Value both(Loc loc, Value a, Value b) { return icmp(loc, P::eq, a, b); }
  Value pure(Value a) { return a; }
  void run() {
    // Two helper calls in one call: found.
    AndOp::create(b, loc, icmp(loc, P::eq, t, have), icmp(loc, P::eq, i, want));
    // A helper that builds only through icmp: found.
    use(both(loc, a, b), both(loc, c, d));
    // One building argument and one pure helper: not found.
    use(icmp(loc, P::eq, a, b), pure(c));
    // A local lambda that builds through a method: found.
    auto w = [&](Value v) { return both(loc, v, v); };
    use(w(a), w(b));
  }
};
