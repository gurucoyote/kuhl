// Handled in the same tick: no error, exit 0.
var p = Promise.reject(new Error("egal"));
p.catch(function () { console.log("gefangen"); });
