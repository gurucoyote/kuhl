console.log("slow start");
await new Promise((r) => setTimeout(r, 60));
console.log("slow end");
export const slow = 1;
export default class Foo {}
