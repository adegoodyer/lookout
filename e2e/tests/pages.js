// The pages the tests visit - every page lookout has, on the example repo.
module.exports = {
  pages: [
    "/",
    "/?status=live&sort=-steps",
    "/?checks=warnings",
    "/p/example/ledger",
    "/p/example/ledger?v=feature-search",
    "/p/example/ledger/doc/spec",
    "/p/example/ledger/decisions",
    "/p/example/ledger/decisions?v=feature-search",
    "/p/example/ledger/doc/adr-0002",
    "/p/example/beacon",
    "/p/example/parcel",
    "/p/example/ledger/doc/roadmap?diff=1&v=feature-search",
    "/worktrees",
    "/activity",
    "/yours",
    "/search?q=a",
    "/settings",
    "/about",
    "/no-such-page",
  ],
};
