"use strict";

const byID = (id) => document.getElementById(id);
const connectPanel = byID("connect-panel");
const connectForm = byID("connect-form");
const keyInput = byID("api-key");
const connectButton = byID("connect-button");
const workspace = byID("workspace");
const connectionStatus = byID("connection-status");
const disconnectButton = byID("disconnect");
const search = byID("note-search");
const refreshButton = byID("refresh");
const loadMore = byID("load-more");
const grid = byID("note-grid");
const empty = byID("empty-state");
const editor = byID("editor");
const editorForm = byID("editor-form");
const titleInput = byID("note-title");
const bodyInput = byID("note-body");
const saveButton = byID("save-note");
const deleteButton = byID("delete-note");
const confirmDelete = byID("confirm-delete");
const deleteConfirmation = byID("delete-confirmation");
const shortDate = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", year: "numeric" });
const clock = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit", second: "2-digit" });

const state = {
  key: "",
  notes: [],
  query: "",
  depth: 1,
  next: 0,
  loading: null,
  searchTimer: null,
  editing: null,
  writing: false,
  staleEdit: false,
};

function feedback(element, message = "") {
  element.textContent = message;
  element.hidden = !message;
}

function setConnection(label, mode) {
  connectionStatus.textContent = label;
  connectionStatus.dataset.state = mode;
}

async function request(path, { method = "GET", body, version, signal } = {}) {
  const headers = { Authorization: "Bearer " + state.key };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (version) headers["If-Match"] = version;
  const response = await fetch(path, { method, headers, body: JSON.stringify(body), signal });
  if (!response.ok) {
    const result = await response.json().catch(() => ({}));
    const error = new Error(result.error || "The request failed. Try again.");
    error.status = response.status;
    throw error;
  }
  return response.status === 204 ? null : response.json();
}

function disconnect(message = "") {
  state.loading?.abort();
  state.loading = null;
  clearTimeout(state.searchTimer);
  state.key = "";
  state.notes = [];
  state.query = "";
  state.depth = 1;
  state.next = 0;
  search.value = "";
  grid.replaceChildren();
  empty.hidden = true;
  loadMore.hidden = true;
  loadMore.disabled = false;
  refreshButton.disabled = false;
  if (editor.open) editor.close();
  editorForm.reset();
  keyInput.value = "";
  workspace.hidden = true;
  connectPanel.hidden = false;
  disconnectButton.hidden = true;
  setConnection("Disconnected", "off");
  feedback(byID("connect-feedback"), message);
  keyInput.focus();
}

async function loadPages(query, depth, before, signal) {
  const notes = [];
  let cursor = before;
  let pages = 0;
  for (let i = 0; i < depth; i++) {
    const params = new URLSearchParams({ limit: "12", q: query });
    if (cursor) params.set("before", String(cursor));
    const page = await request("/notes?" + params, { signal });
    notes.push(...page.notes);
    pages++;
    cursor = page.next_before || 0;
    if (!cursor) break;
  }
  return { notes, cursor, pages };
}

function showNotes(notes) {
  const activeNote = document.activeElement?.dataset.noteId;
  const cards = document.createDocumentFragment();
  for (const note of notes) {
    const card = byID("note-template").content.cloneNode(true);
    const button = card.querySelector("button");
    const date = card.querySelector("time");
    button.dataset.noteId = String(note.id);
    button.setAttribute("aria-label", "Edit note: " + note.title);
    date.dateTime = note.updated_at;
    date.textContent = shortDate.format(new Date(note.updated_at));
    card.querySelector(".note-title").textContent = note.title;
    card.querySelector(".note-excerpt").textContent = note.body.trim() || "No note text";
    button.addEventListener("click", () => openEditor(note));
    cards.append(card);
  }
  grid.replaceChildren(cards);
  if (activeNote) {
    (grid.querySelector('[data-note-id="' + activeNote + '"]') || search).focus();
  }
}

async function refresh({ append = false, initial = false, manual = false } = {}) {
  if (!state.key) return false;
  state.loading?.abort();
  const controller = new AbortController();
  state.loading = controller;
  refreshButton.disabled = true;
  loadMore.disabled = true;
  if (manual) byID("sync-status").textContent = "Refreshing…";

  const query = search.value.trim();
  const sameQuery = query === state.query;
  const appendPage = append && sameQuery && state.next > 0;
  const depth = appendPage || !sameQuery ? 1 : state.depth;
  try {
    const signal = controller.signal;
    const [stats, page] = await Promise.all([
      request("/notes/stats", { signal }),
      loadPages(query, depth, appendPage ? state.next : 0, signal),
    ]);
    if (signal.aborted) return false;
    const notes = appendPage ? state.notes.concat(page.notes) : page.notes;
    const changed = notes.length !== state.notes.length || notes.some((note, i) =>
      note.id !== state.notes[i]?.id || note.updated_at !== state.notes[i]?.updated_at);
    state.notes = notes;
    state.query = query;
    state.depth = appendPage ? state.depth + page.pages : page.pages;
    state.next = page.cursor;
    if (changed) showNotes(notes);
    if (appendPage && notes.length) {
      const firstNew = notes[notes.length - page.notes.length];
      if (firstNew) grid.querySelector('[data-note-id="' + firstNew.id + '"]')?.focus();
    }
    byID("total-notes").textContent = stats.total;
    byID("recent-notes").textContent = stats.updated_week;
    byID("last-edit").textContent = stats.last_updated ? shortDate.format(new Date(stats.last_updated)) : "—";
    empty.hidden = notes.length > 0;
    empty.textContent = query ? "No notes match your search." : "No notes yet. Create your first note to get started.";
    loadMore.hidden = !state.next;
    byID("sync-status").textContent = "Last synced at " + clock.format(new Date());
    feedback(byID("library-feedback"));
    setConnection("Live", "live");
    return true;
  } catch (error) {
    if (controller.signal.aborted) return false;
    controller.abort();
    if (error.status === 401) {
      disconnect("The API key was rejected. Enter your current key.");
    } else if (initial) {
      feedback(byID("connect-feedback"), "Could not connect. Try again.");
      setConnection("Disconnected", "off");
    } else {
      feedback(byID("library-feedback"), "Could not refresh notes. Try again.");
      byID("sync-status").textContent = "";
      setConnection("Sync interrupted", "stale");
    }
    return false;
  } finally {
    if (state.loading === controller) {
      state.loading = null;
      refreshButton.disabled = false;
      loadMore.disabled = false;
    }
  }
}

connectForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (connectButton.disabled) return;
  state.key = keyInput.value.trim();
  if (!state.key) {
    feedback(byID("connect-feedback"), "Enter an API key.");
    return;
  }
  feedback(byID("connect-feedback"));
  connectButton.disabled = true;
  connectButton.textContent = "Connecting…";
  setConnection("Connecting", "off");
  if (await refresh({ initial: true })) {
    keyInput.value = "";
    connectPanel.hidden = true;
    workspace.hidden = false;
    disconnectButton.hidden = false;
    byID("new-note").focus();
  } else {
    state.key = "";
    keyInput.value = "";
    keyInput.focus();
  }
  connectButton.disabled = false;
  connectButton.textContent = "Connect";
});

function openEditor(note = null) {
  state.editing = note;
  state.staleEdit = false;
  byID("editor-heading").textContent = note ? "Edit note" : "New note";
  titleInput.value = note?.title || "";
  bodyInput.value = note?.body || "";
  deleteButton.hidden = !note;
  deleteConfirmation.hidden = true;
  feedback(byID("editor-feedback"));
  setWriting(false);
  editor.showModal();
  titleInput.focus();
}

function setWriting(writing) {
  state.writing = writing;
  titleInput.readOnly = writing;
  bodyInput.readOnly = writing;
  saveButton.disabled = writing || state.staleEdit;
  deleteButton.disabled = writing || state.staleEdit;
  confirmDelete.disabled = writing || state.staleEdit;
  byID("cancel-delete").disabled = writing;
  byID("close-editor").disabled = writing;
}

async function mutateNote(method, body) {
  if (state.writing || state.staleEdit) return;
  const note = state.editing;
  const path = note ? "/notes/" + note.id : "/notes";
  setWriting(true);
  feedback(byID("editor-feedback"));
  try {
    await request(path, { method, body, version: note && JSON.stringify(note.updated_at) });
  } catch (error) {
    if (error.status === 401) {
      disconnect("The API key was rejected. Enter your current key.");
    } else {
      if (error.status === 412) state.staleEdit = true;
      feedback(byID("editor-feedback"), error.message);
      if (method === "DELETE") {
        deleteConfirmation.hidden = true;
        byID("close-editor").focus();
      }
    }
    return;
  } finally {
    setWriting(false);
  }
  if (method === "POST") {
    search.value = "";
    state.depth = 1;
  }
  editor.close();
  void refresh();
}

editorForm.addEventListener("submit", (event) => {
  event.preventDefault();
  const title = titleInput.value.trim();
  const body = bodyInput.value;
  if (!title || [...title].length > 200 || [...body].length > 10000) {
    feedback(byID("editor-feedback"), "Enter a title of 1 to 200 characters and a note of up to 10,000 characters.");
    return;
  }
  void mutateNote(state.editing ? "PUT" : "POST", { title, body });
});
editor.addEventListener("cancel", (event) => {
  if (state.writing) event.preventDefault();
});
byID("new-note").addEventListener("click", () => openEditor());
byID("close-editor").addEventListener("click", () => editor.close());
deleteButton.addEventListener("click", () => {
  deleteConfirmation.hidden = false;
  byID("cancel-delete").focus();
});
byID("cancel-delete").addEventListener("click", () => {
  deleteConfirmation.hidden = true;
  deleteButton.focus();
});
confirmDelete.addEventListener("click", () => void mutateNote("DELETE"));
disconnectButton.addEventListener("click", () => disconnect());
refreshButton.addEventListener("click", () => void refresh({ manual: true }));
loadMore.addEventListener("click", () => void refresh({ append: true }));
search.addEventListener("input", () => {
  state.loading?.abort();
  clearTimeout(state.searchTimer);
  state.searchTimer = setTimeout(() => void refresh(), 250);
});

function liveRefresh() {
  if (!workspace.hidden && !document.hidden && !state.loading && !editor.open && !state.writing) {
    void refresh();
  }
}
document.addEventListener("visibilitychange", liveRefresh);
setInterval(liveRefresh, 15000);
