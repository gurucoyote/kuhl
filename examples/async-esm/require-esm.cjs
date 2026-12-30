// require() of an ESM graph with top-level await must fail like Node:
// ERR_REQUIRE_ASYNC_MODULE. This half stays true after the async path lands.
try {
  require("./config.mjs");
  console.log("require unexpectedly succeeded");
} catch (err) {
  console.log("require", err.code);
}
