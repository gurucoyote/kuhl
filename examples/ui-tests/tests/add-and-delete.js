// "I add a note, it is still there after a reload, then I delete it and it is gone."
exports.title = 'Notes: add and delete';

// The server refuses to save. The test has to notice.
exports.counterCheck = {
  sabotage: ({ page }) => page.route('**/api/notes', (r) => (r.request().method() === 'POST' ? r.fulfill({ status: 500 }) : r.fallback())),
  message: 'message after adding',
};

exports.run = async ({ page, expect }) => {
  const title = `TEST-${Date.now()}-Knüpf & tie`;
  const dialog = page.getByRole('dialog', { name: 'Add note' });
  const note = page.getByRole('list', { name: 'Notes' }).getByRole('listitem').filter({ hasText: title });
  await page.goto('/');

  await page.getByRole('button', { name: 'Add note' }).click();
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog.getByRole('alert'), 'hint about the empty title').toHaveText('Please enter a title.');

  await dialog.getByRole('textbox', { name: 'Title' }).fill(title);
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByRole('status'), 'message after adding').toHaveText('Note added.');
  await expect(dialog, 'dialog is closed').toBeHidden();
  await page.reload();
  await expect(note, 'note is still there after a reload').toBeVisible();

  await page.getByRole('button', { name: `Delete ${title}` }).click();
  await expect(page.getByRole('status'), 'message after deleting').toHaveText('Note deleted.');
  await expect(note, 'note is gone').toBeHidden();
};
