package tui

import "github.com/peggco/pegg/internal/tui/components"

func (a *App) noticeCenter() *noticeCenter {
	a.noticeInit.Do(func() {
		a.notices = newNoticeCenter(a.requestRedraw)
	})
	return a.notices
}

func (a *App) showErrorKey(key, msg string) {
	msg = applyNoticeHook("error", msg, "error")
	a.noticeCenter().Push(components.NoticeError, msg, key)
}

func (a *App) clearNoticeKey(key string) {
	a.noticeCenter().DismissKey(key)
}

func (a *App) dismissNotice(id uint64) {
	a.noticeCenter().Dismiss(id)
	a.requestRedraw()
}
