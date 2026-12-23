import type { RefObject } from 'preact'
import { useEffect, useState } from 'preact/hooks'

// Less than this is a browser bar coming or going, not a keyboard.
const MIN_KEYBOARD = 120

// In fullscreen Chrome on Android leaves out the navigation bar, which comes
// back under the keyboard: the visible part is this much lower than it says.
const NAVIGATION_BAR = 24

export interface ScreenKeyboard {
  top: number // what of the page is above the visible part, in px
  bottom: number // and what is under the keyboard
  chat: boolean // it writes in the chat, not on the desktop
}

// A phone's keyboard lies over the page, and the browser moves the page up
// until the field shows: the stream is gone while one writes. While it is
// open the room keeps to the part that is visible. (Letting the keyboard
// resize the page instead, interactive-widget, would turn a small phone's
// media queries to landscape.)
export function useScreenKeyboard(page: RefObject<HTMLElement | null>): ScreenKeyboard | null {
  const [keyboard, setKeyboard] = useState<ScreenKeyboard | null>(null)
  useEffect(() => {
    const view = window.visualViewport
    if (!view) return
    const change = () => {
      const height = document.documentElement.clientHeight
      const field = document.activeElement
      // Zoomed in, the visible part is smaller too; that is left alone.
      const open = view.scale < 1.05 && height - view.height > MIN_KEYBOARD
        && field instanceof HTMLTextAreaElement && !!page.current?.contains(field) && !field.closest('[role="dialog"]')
      if (!open) { setKeyboard(null); return }
      const top = Math.round(view.offsetTop)
      const bottom = Math.max(0, Math.round(height - view.height - view.offsetTop)) + (document.fullscreenElement ? NAVIGATION_BAR : 0)
      const chat = !!field.closest('aside, [data-chat-stage]')
      setKeyboard((now) => now && now.top === top && now.bottom === bottom && now.chat === chat ? now : { top, bottom, chat })
    }
    view.addEventListener('resize', change)
    view.addEventListener('scroll', change)
    document.addEventListener('focusin', change)
    return () => {
      view.removeEventListener('resize', change)
      view.removeEventListener('scroll', change)
      document.removeEventListener('focusin', change)
    }
  }, [page])
  // A swipe with nothing of its own to scroll would move the visible part over
  // the page: the text box slides out of sight and jumps back once the room has
  // followed. What does scroll keeps the swipe to itself (overscroll-behavior).
  const chat = keyboard?.chat ?? false
  useEffect(() => {
    if (!chat) return
    const hold = (e: TouchEvent) => {
      if (e.touches.length > 1 || !e.cancelable) return
      for (let el = e.target as Element | null; el && el !== page.current; el = el.parentElement) {
        if (el.closest('[role="dialog"]')) return
        if (el.scrollHeight > el.clientHeight && /auto|scroll/.test(getComputedStyle(el).overflowY)) return
      }
      e.preventDefault()
    }
    document.addEventListener('touchmove', hold, { passive: false })
    return () => document.removeEventListener('touchmove', hold)
  }, [chat, page])
  return keyboard
}
