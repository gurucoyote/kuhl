const v = await new Promise((r) => setTimeout(() => r(3), 3));
console.log(v);
function boom() {
  throw new Error("boom");
}
boom();
export {};
