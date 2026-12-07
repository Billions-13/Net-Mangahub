package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	tcpclient "mangahub/internal/tcp/client"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type loginView struct {
	form       *tview.Form
	user, pass *tview.InputField
	busy       bool
}

type browserView struct {
	search *tview.InputField
	table  *tview.Table
}

type detailsView struct {
	text   *tview.TextView
	form   *tview.Form
	status *tview.DropDown
}

type libraryView struct {
	table   *tview.Table
	info    *tview.TextView
	chapter *tview.InputField
	status  *tview.DropDown
	form    *tview.Form
}

func center(p tview.Primitive, width, height int) tview.Primitive {
	return tview.NewFlex().
		AddItem(nil, 0, 1, false).
		AddItem(tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(nil, 0, 1, false).
			AddItem(p, height, 0, true).
			AddItem(nil, 0, 1, false), width, 0, true).
		AddItem(nil, 0, 1, false)
}

func setHeader(t *tview.Table, names ...string) {
	for col, name := range names {
		t.SetCell(0, col, tview.NewTableCell(name).SetSelectable(false).
			SetAttributes(tcell.AttrBold).SetExpansion(1))
	}
}

func setRow(t *tview.Table, row int, values ...string) {
	for col, v := range values {
		t.SetCell(row, col, tview.NewTableCell(tview.Escape(v)).SetExpansion(1).SetMaxWidth(50))
	}
}

// ---- Login / Register ----

func (a *App) buildLogin() tview.Primitive {
	v := &a.login
	v.user = tview.NewInputField().SetLabel("Username ").SetFieldWidth(32)
	v.pass = tview.NewInputField().SetLabel("Password ").SetFieldWidth(32).SetMaskCharacter('*')
	v.form = tview.NewForm().
		AddFormItem(v.user).
		AddFormItem(v.pass).
		AddButton("Login", func() { a.authenticate(false) }).
		AddButton("Register", func() { a.authenticate(true) }).
		AddButton("Quit", a.Stop)
	v.form.SetBorder(true).SetTitle(" Login / Register ")
	return center(v.form, 56, 9)
}

func (a *App) resetLogin() {
	a.login.user.SetText("")
	a.login.pass.SetText("")
	a.login.busy = false
	a.login.form.SetFocus(0)
}

func (a *App) authenticate(register bool) {
	v := &a.login
	name, pass := strings.TrimSpace(v.user.GetText()), v.pass.GetText()
	if name == "" || pass == "" {
		a.fail("Enter a username and a password.")
		return
	}
	if v.busy {
		return
	}
	v.busy = true
	a.info("Contacting the server...")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestLimit)
		defer cancel()
		var token string
		var err error
		if register {
			err = a.api.Register(ctx, name, pass)
		}
		if err == nil {
			token, err = a.api.Login(ctx, name, pass)
		}
		a.update(func() {
			v.busy = false
			if err != nil {
				a.fail(err.Error())
				return
			}
			v.pass.SetText("")
			a.startSession(name, token)
		})
	}()
}

// ---- Manga Browser ----

func (a *App) buildBrowser() tview.Primitive {
	v := &a.browser
	v.search = tview.NewInputField().SetLabel(" Search (title, author, genre): ")
	v.table = tview.NewTable().SetSelectable(true, false).SetFixed(1, 0)
	v.table.SetBorder(true).SetTitle(" Manga Browser ")
	v.search.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			a.search(v.search.GetText())
		case tcell.KeyTab, tcell.KeyDown:
			a.ui.SetFocus(v.table)
		}
	})
	v.table.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyTab || key == tcell.KeyBacktab {
			a.ui.SetFocus(v.search)
		}
	})
	v.table.SetSelectedFunc(func(row, _ int) {
		if row >= 1 && row <= len(a.results) {
			a.openDetails(a.results[row-1].ID)
		}
	})
	return tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(v.search, 1, 0, true).
		AddItem(v.table, 0, 1, false)
}

// loadCatalog fills the browser and the title lookup used by the library.
func (a *App) loadCatalog() { a.search("") }

func (a *App) search(query string) {
	query = strings.TrimSpace(query)
	var found []Manga
	a.call(func(ctx context.Context, api *API) (err error) {
		found, err = api.Search(ctx, query)
		return err
	}, func(err error) {
		if err != nil {
			a.results = nil
			a.browser.table.Clear()
			a.fail(err.Error())
			return
		}
		a.results = found
		t := a.browser.table
		t.Clear()
		setHeader(t, "Title", "Author", "Genres", "Status", "Chapters")
		for i, m := range found {
			a.catalog[m.ID] = m
			setRow(t, i+1, m.Title, m.Author, strings.Join(m.Genres, ", "), m.Status, strconv.Itoa(int(m.TotalChapters)))
		}
		a.renderLibrary()
		if len(found) == 0 {
			a.info("No manga matched your search.")
			if a.current == pageBrowser {
				a.ui.SetFocus(a.browser.search)
			}
			return
		}
		t.Select(1, 0).ScrollToBeginning()
		if a.current == pageBrowser {
			a.ui.SetFocus(t)
		}
	})
}

// ---- Manga Details ----

func (a *App) buildDetails() tview.Primitive {
	v := &a.details
	v.text = tview.NewTextView().SetDynamicColors(true).SetWordWrap(true)
	v.text.SetBorder(true).SetTitle(" Manga Details ")
	v.status = tview.NewDropDown().SetLabel("Status ").SetOptions(statuses, nil)
	v.form = tview.NewForm().
		AddFormItem(v.status).
		AddButton("Add to library", a.addCurrent).
		AddButton("Discuss", func() {
			a.chat.room.SetText(a.detail.ID)
			a.show(pageChat)
			a.joinRoom()
		}).
		AddButton("Back", func() {
			if a.back != "" {
				a.show(a.back)
			} else {
				a.show(pageBrowser)
			}
		})
	return tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(v.text, 0, 1, false).
		AddItem(v.form, 5, 0, true)
}

func (a *App) openDetails(id string) {
	from := a.current
	var m Manga
	a.call(func(ctx context.Context, api *API) (err error) {
		m, err = api.Manga(ctx, id)
		return err
	}, func(err error) {
		if err != nil {
			a.fail(err.Error())
			return
		}
		a.catalog[m.ID] = m
		a.back = from
		a.renderDetails(m)
		a.details.status.SetCurrentOption(0)
		a.details.form.SetFocus(0)
		a.show(pageDetails)
	})
}

func (a *App) renderDetails(m Manga) {
	a.detail = m
	a.details.text.SetText(fmt.Sprintf("[::b]%s[::-]\n\nAuthor:   %s\nGenres:   %s\nStatus:   %s\nChapters: %d\n\n%s",
		tview.Escape(m.Title), tview.Escape(m.Author), tview.Escape(strings.Join(m.Genres, ", ")),
		tview.Escape(m.Status), m.TotalChapters, tview.Escape(m.Description)))
}

func (a *App) addCurrent() {
	id := a.detail.ID
	_, status := a.details.status.GetCurrentOption()
	a.call(func(ctx context.Context, api *API) error {
		return api.Add(ctx, id, status)
	}, func(err error) {
		if err != nil {
			a.fail(err.Error())
			return
		}
		a.success("Added to your library.")
		a.reloadLibrary()
	})
}

// ---- My Library and progress editing ----

func (a *App) buildLibrary() tview.Primitive {
	t := tview.NewTable().SetSelectable(true, false).SetFixed(1, 0)
	t.SetBorder(true).SetTitle(" My Library (Enter: update, r: reload) ")
	t.SetSelectedFunc(func(row, _ int) {
		if row >= 1 && row <= len(a.entries) {
			a.openEdit(a.entries[row-1])
		}
	})
	t.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		if ev.Key() == tcell.KeyRune && ev.Rune() == 'r' {
			a.openLibrary()
			return nil
		}
		return ev
	})
	a.library.table = t
	return t
}

func (a *App) openLibrary() {
	a.show(pageLibrary)
	a.reloadLibrary()
}

// reloadLibrary fetches the authoritative state without moving the user.
func (a *App) reloadLibrary() {
	s := a.s
	if s == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx, requestLimit)
		defer cancel()
		entries, err := s.api.Library(ctx)
		if s.ctx.Err() != nil {
			return
		}
		a.updateFor(s, func() {
			switch {
			case IsUnauthorized(err):
				a.logout("Session expired. Please log in again.")
			case err != nil:
				a.fail("Library: " + err.Error())
			default:
				a.entries = mergeEntries(a.entries, entries)
				a.renderLibrary()
			}
		})
	}()
}

// mergeEntries keeps a newer local version if a slow response arrives late.
func mergeEntries(old, fresh []Entry) []Entry {
	known := make(map[string]Entry, len(old))
	for _, e := range old {
		known[e.MangaID] = e
	}
	for i, e := range fresh {
		if prev, ok := known[e.MangaID]; ok && prev.Version > e.Version {
			fresh[i] = prev
		}
	}
	return fresh
}

func (a *App) title(id string) string {
	if m, ok := a.catalog[id]; ok {
		return m.Title
	}
	return id
}

func (a *App) renderLibrary() {
	t := a.library.table
	selected := ""
	if row, _ := t.GetSelection(); row >= 1 && row < t.GetRowCount() {
		selected, _ = t.GetCell(row, 0).GetReference().(string)
	}
	t.Clear()
	setHeader(t, "Title", "Status", "Chapter", "Version", "Updated (UTC)")
	if len(a.entries) == 0 {
		t.SetCell(1, 0, tview.NewTableCell("Your library is empty. Press F2 to find manga.").SetSelectable(false))
		return
	}
	pick := 1
	for i, e := range a.entries {
		total := "?"
		if m, ok := a.catalog[e.MangaID]; ok {
			total = strconv.Itoa(int(m.TotalChapters))
		}
		updated := strings.Replace(e.UpdatedAt, "T", " ", 1)
		if len(updated) > 19 {
			updated = updated[:19]
		}
		setRow(t, i+1, a.title(e.MangaID), e.Status, fmt.Sprintf("%d / %s", e.CurrentChapter, total),
			strconv.FormatInt(e.Version, 10), updated)
		t.GetCell(i+1, 0).SetReference(e.MangaID)
		if e.MangaID == selected {
			pick = i + 1
		}
	}
	t.Select(pick, 0)
}

// applyProgress handles a TCP progress_updated event.
func (a *App) applyProgress(ev tcpclient.Event) {
	for i := range a.entries {
		if a.entries[i].MangaID != ev.MangaID {
			continue
		}
		if ev.Version <= a.entries[i].Version {
			return // duplicate, or the echo of our own update
		}
		a.entries[i].CurrentChapter = ev.Chapter
		a.entries[i].Version = ev.Version
		a.renderLibrary()
		a.success(fmt.Sprintf("Synced: %s is now at chapter %d.", a.title(ev.MangaID), ev.Chapter))
		break
	}
	a.reloadLibrary() // the event has no status field, and the row may be new
}

func (a *App) buildEdit() tview.Primitive {
	v := &a.library
	v.info = tview.NewTextView()
	v.chapter = tview.NewInputField().SetLabel("Chapter ").SetFieldWidth(8).
		SetAcceptanceFunc(tview.InputFieldInteger)
	v.status = tview.NewDropDown().SetLabel("Status  ").SetOptions(statuses, nil)
	v.form = tview.NewForm().
		AddFormItem(v.chapter).
		AddFormItem(v.status).
		AddButton("Save", a.saveEdit).
		AddButton("Cancel", func() { a.show(pageLibrary) })
	box := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(v.info, 2, 0, false).
		AddItem(v.form, 0, 1, true)
	box.SetBorder(true).SetTitle(" Update Progress ")
	return center(box, 56, 12)
}

func (a *App) openEdit(e Entry) {
	a.editing = e
	v := &a.library
	limit := ""
	if m, ok := a.catalog[e.MangaID]; ok {
		limit = fmt.Sprintf("Allowed: 0 to %d", m.TotalChapters)
	}
	v.info.SetText(a.title(e.MangaID) + "\n" + limit)
	v.chapter.SetText(strconv.Itoa(int(e.CurrentChapter)))
	for i, s := range statuses {
		if s == e.Status {
			v.status.SetCurrentOption(i)
		}
	}
	v.form.SetFocus(0)
	a.show(pageEdit)
	a.ui.SetFocus(v.form)
}

func (a *App) saveEdit() {
	e := a.editing
	chapter, err := strconv.ParseInt(a.library.chapter.GetText(), 10, 32)
	if err != nil {
		a.fail("Chapter must be a whole number.")
		return
	}
	_, status := a.library.status.GetCurrentOption()
	var saved Entry
	a.call(func(ctx context.Context, api *API) (err error) {
		// The version read when the form opened protects newer data.
		saved, err = api.Update(ctx, e.MangaID, int32(chapter), status, e.Version)
		return err
	}, func(err error) {
		if err != nil {
			a.fail(err.Error())
			a.reloadLibrary()
			if apiErr, ok := err.(*APIError); ok && apiErr.Status == 409 {
				a.show(pageLibrary) // reopen the row to edit the newest version
			}
			return
		}
		for i := range a.entries {
			if a.entries[i].MangaID == saved.MangaID && saved.Version >= a.entries[i].Version {
				a.entries[i] = saved
			}
		}
		a.renderLibrary()
		a.show(pageLibrary)
		a.success("Progress saved.")
	})
}
