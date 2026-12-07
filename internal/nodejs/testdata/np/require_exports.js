// A package that lists "exports" answers only for the paths it names; a
// subpath outside that list must be refused, not loaded from disk.
try {
  console.log("pkg:", require("pkg")());
} catch (e) {
  console.log("pkg: error " + (e.code || e.message));
}
try {
  console.log("pkg/other:", require("pkg/other"));
} catch (e) {
  console.log("pkg/other: " + (e.code || e.message));
}
