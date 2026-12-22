import { useEffect, useState } from 'react'
import { Button } from '@radix-ui/themes'
import type { ZoneRendererProps } from '@/features/zone/types'
import { useTaskRendererLabels } from '@/features/zone/labels'
import { Markdown } from './Markdown'

// RedirectRenderer sends the browser to the payment session's checkout when its
// zone is interactive, and otherwise only shows the content.
export function RedirectRenderer({ payload, interactive }: ZoneRendererProps<'REDIRECT'> & { interactive: boolean }) {
  const { labels } = useTaskRendererLabels()
  const { checkout_url, content } = payload
  const sessionKey = `nsw:redirected:${checkout_url}`

  const [hasRedirected, setHasRedirected] = useState(() => {
    try {
      return sessionStorage.getItem(sessionKey) === 'true'
    } catch {
      // sessionStorage unavailable — treat as already redirected to prevent loops
      return true
    }
  })

  useEffect(() => {
    if (!interactive || !checkout_url || hasRedirected) return
    let storageSaved = false
    try {
      sessionStorage.setItem(sessionKey, 'true')
      storageSaved = true
    } catch (err) {
      console.error('Failed to set sessionStorage:', err)
    }
    if (storageSaved && (checkout_url.startsWith('https://') || checkout_url.startsWith('http://'))) {
      window.location.href = checkout_url
    }
  }, [interactive, checkout_url, hasRedirected, sessionKey])

  const handleGoToSession = () => {
    if (checkout_url && (checkout_url.startsWith('https://') || checkout_url.startsWith('http://'))) {
      window.location.href = checkout_url
    }
  }

  const handleReset = () => {
    try {
      sessionStorage.removeItem(sessionKey)
    } catch (err) {
      console.error('Failed to remove sessionStorage key:', err)
    }
    setHasRedirected(false)
  }

  if (interactive && hasRedirected) {
    return (
      <div className="rounded-2xl bg-primary-subtle/40 p-6 text-sm text-foreground-muted shadow-sm transition-all duration-300">
        <div className="flex items-center gap-3 mb-4">
          <div className="p-2 bg-primary-subtle rounded-full text-primary-strong">
            <svg
              xmlns="http://www.w3.org/2000/svg"
              className="w-5 h-5"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              strokeWidth={2}
            >
              <path
                strokeLinecap="round"
                strokeLinejoin="round"
                d="M10 6H6a2 2 0 00-2 2v10a2 2 0 002 2h10a2 2 0 002-2v-4M14 4h6m0 0v6m0-6L10 14"
              />
            </svg>
          </div>
          <div>
            <h4 className="font-semibold text-primary-strong text-base">{labels.redirect.redirectedTitle}</h4>
            <p className="text-xs text-foreground-muted">{labels.redirect.redirectedDescription}</p>
          </div>
        </div>

        <div className="text-foreground-muted mb-6 bg-app-surface/70 p-4 rounded-xl">
          <Markdown
            content={content}
            components={{
              p: ({ children }) => <p className="text-foreground-muted leading-relaxed mb-2 last:mb-0">{children}</p>,
              h3: ({ children }) => <h3 className="text-base font-semibold text-foreground mt-2 mb-1">{children}</h3>,
            }}
          />
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <Button
            type="button"
            size="3"
            onClick={handleGoToSession}
            className="cursor-pointer font-medium shadow-sm flex items-center gap-2"
          >
            {labels.redirect.returnToPayment}
            <svg
              xmlns="http://www.w3.org/2000/svg"
              className="w-4 h-4"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              strokeWidth={2}
            >
              <path strokeLinecap="round" strokeLinejoin="round" d="M14 5l7 7m0 0l-7 7m7-7H3" />
            </svg>
          </Button>

          <Button
            type="button"
            variant="ghost"
            color="gray"
            size="3"
            onClick={handleReset}
            className="cursor-pointer text-foreground-muted hover:text-foreground transition-colors"
          >
            {labels.redirect.resetRedirection}
          </Button>
        </div>
      </div>
    )
  }

  return (
    <div className="rounded-2xl bg-primary-subtle/40 p-6 text-sm text-foreground-muted">
      {interactive && <p className="mb-3 font-medium text-primary-strong">{labels.redirect.redirecting}</p>}
      <Markdown
        content={content}
        components={{
          h3: ({ children }) => <h3 className="text-base font-semibold text-foreground mt-2 mb-1">{children}</h3>,
        }}
      />
    </div>
  )
}
