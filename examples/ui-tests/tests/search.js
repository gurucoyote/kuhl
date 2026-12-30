// "I type part of a title in the search and only see the notes that match."
exports.title = 'Notes: search';

// Typing in the search field has no effect.
exports.counterCheck = {
  sabotage: ({ page }) => page.addInitScript(() => addEventListener('input', (e) => e.stopImmediatePropagation(), true)),
  message: 'other notes are hidden',
};

exports.run = async ({ page, expect }) => {
  const notes = page.getByRole('list', { name: 'Notes' });
  const search = page.getByRole('searchbox', { name: 'Search' });
  await page.goto('/');
  await expect(notes.getByText('Buy rope'), 'both notes are listed').toBeVisible();

  await search.fill('BOWL');
  await expect(notes.getByText('Buy rope'), 'other notes are hidden').toBeHidden();
  await expect(notes.getByText('Learn the bowline'), 'search ignores case').toBeVisible();

  await search.fill('no such note');
  await expect(page.getByText('No notes found.'), 'hint for an empty result').toBeVisible();
};
