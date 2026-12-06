const { StringDecoder } = require("string_decoder");

// "ä" is two bytes in UTF-8; splitting between them must not produce garbage.
const bytes = Buffer.from("hällo", "utf8");
const dec = new StringDecoder("utf8");
let out = "";
out += dec.write(bytes.slice(0, 2));
out += dec.write(bytes.slice(2, 4));
out += dec.end(bytes.slice(4));
console.log(out);
console.log(new StringDecoder("base64").write(Buffer.from("hi")));
console.log(new StringDecoder("hex").write(Buffer.from("ff00", "hex")));
