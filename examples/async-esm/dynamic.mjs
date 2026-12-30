// A module that is reached through import() and itself uses top-level await.
const message = await Promise.resolve("dynamic ready");

export default message;
