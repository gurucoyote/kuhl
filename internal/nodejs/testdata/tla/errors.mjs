// Failures stay with the module; link errors come before any body runs.
let first;
try { await import("./bad.mjs"); } catch (e) { first = e; console.log(e.message); }
try { await import("./bad.mjs"); } catch (e) { console.log("same", e === first); }
try { await import("./gone.mjs"); } catch (e) { console.log(e.code); }
try { await import("./noexport.mjs"); } catch (e) { console.log(e.name, e.message); }
try { await import("./noexport2.mjs"); } catch (e) { console.log(e.name, e.message); }
try { await import("./syntax.mjs"); } catch (e) { console.log(e.name, e instanceof SyntaxError); }
