// A stand-in for the form-data package, enough for a Bruno script that builds a
// form and hands it to req.setBody. The script only names the parts; the host
// turns them into bytes, so no stream is involved and a whole file can be
// appended by naming its path.
function FormData() {
  this.__kuhlForm = true;
  this.__fields = [];
}

FormData.prototype.append = function (name, value) {
  if (value !== null && value !== undefined && typeof value === "object") {
    if (typeof value.path === "string") {
      this.__fields.push({ name: String(name), value: value.path, file: true });
      return this;
    }
    if (typeof value.getPath === "function") {
      this.__fields.push({ name: String(name), value: String(value.getPath()), file: true });
      return this;
    }
    throw new TypeError(
      "form-data: only strings and objects with a path can be appended, " +
        "not a stream or a buffer"
    );
  }
  this.__fields.push({ name: String(name), value: String(value), file: false });
  return this;
};

FormData.prototype.getHeaders = function () {
  return { "content-type": "multipart/form-data" };
};

FormData.prototype.getBoundary = function () {
  return "";
};

module.exports = FormData;
