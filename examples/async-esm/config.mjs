// A configuration-like ES module with top-level await and a live export.
// Vite 2 / SvelteKit 1 loads a real config file this way.
export let counter = 0;

export const ready = await new Promise((resolve) => {
  setTimeout(() => resolve("ready"), 5);
});

export function bump() {
  counter += 1;
}

export default { ready, counter };
