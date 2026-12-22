import type { MouseEvent } from 'react'
import ReactMarkdown, { defaultUrlTransform, type Components, type ExtraProps } from 'react-markdown'
import { useUpload } from '@opennsw/jsonforms-renderers'
import { CopyableCode } from './CopyableCode'

// A template links to a task's file as [label](files:<ref>), where <ref> is the
// file field's value: a reference the backend issued to this reader.
const FILE_LINK_SCHEME = 'files:'

// fileRef returns the file reference a files: link points at, or undefined
// for any other link. A files: link with an empty field points at no file.
function fileRef(href: string | undefined): string | undefined {
  if (!href?.startsWith(FILE_LINK_SCHEME)) return undefined
  return href.slice(FILE_LINK_SCHEME.length) || undefined
}

// A template marks a value the reader may need to quote elsewhere, such as a
// reference number, as [`<value>`](copy:): the value shows as code with a copy
// button. Code outside such a link has no button.
const COPY_LINK_SCHEME = 'copy:'

// react-markdown drops the URL of a link whose scheme it does not know, so
// files: and copy: links are kept as they are and every other URL gets its
// default treatment.
function urlTransform(url: string): string {
  return url.startsWith(FILE_LINK_SCHEME) || url.startsWith(COPY_LINK_SCHEME) ? url : defaultUrlTransform(url)
}

// textOf returns the text of a markdown element without its formatting.
function textOf(node: ExtraProps['node']): string {
  return (node?.children ?? [])
    .map((child) => (child.type === 'text' ? child.value : child.type === 'element' ? textOf(child) : ''))
    .join('')
}

// copyValue returns the value a copy: link copies: its text, trimmed. Blank
// text, or the bare backticks an empty template value leaves ([``](copy:)), is
// no value.
function copyValue(node: ExtraProps['node']): string {
  const value = textOf(node).trim()
  return /^`*$/.test(value) ? '' : value
}

// Markdown draws a template's markdown in the portal's styles, with its file
// links and copyable values. components replaces the elements a caller styles
// its own way.
export function Markdown({ content, components }: { content: string; components?: Components }) {
  const uploadCtx = useUpload()

  return (
    <ReactMarkdown
      urlTransform={urlTransform}
      components={{
        h1: ({ children }) => <h1 className="text-xl font-bold text-foreground mt-4 mb-2">{children}</h1>,
        h2: ({ children }) => <h2 className="text-lg font-semibold text-foreground mt-4 mb-2">{children}</h2>,
        h3: ({ children }) => <h3 className="text-base font-semibold text-foreground mt-3 mb-1">{children}</h3>,
        p: ({ children }) => <p className="text-foreground-muted">{children}</p>,
        a: ({ children, href, node }) => {
          if (href?.startsWith(COPY_LINK_SCHEME)) {
            const value = copyValue(node)
            return value ? <CopyableCode value={value} /> : null
          }

          const ref = fileRef(href)
          if (href?.startsWith(FILE_LINK_SCHEME) && !ref) {
            return <span>{children}</span>
          }

          if (ref) {
            const handleClick = (e: MouseEvent<HTMLAnchorElement>) => {
              e.preventDefault()
              if (uploadCtx?.getDownloadUrl) {
                // Synchronously open a new blank window to bypass browser popup blockers.
                // We omit 'noopener,noreferrer' features here because it causes window.open to return null.
                const newWindow = window.open('about:blank', '_blank')
                if (newWindow) {
                  newWindow.opener = null // Secure against reverse tabnabbing
                }

                uploadCtx
                  .getDownloadUrl(ref)
                  .then(({ url }) => {
                    if (newWindow) {
                      newWindow.location.href = url
                    }
                  })
                  .catch((err) => {
                    console.error('Failed to resolve secure download url from context', err)
                    if (newWindow) {
                      newWindow.close()
                    }
                  })
              }
            }

            return (
              <a href={href} onClick={handleClick} className="text-primary-strong hover:underline cursor-pointer">
                {children}
              </a>
            )
          }

          return (
            <a href={href} target="_blank" rel="noreferrer" className="text-primary-strong hover:underline">
              {children}
            </a>
          )
        },
        strong: ({ children }) => <strong className="font-semibold text-foreground">{children}</strong>,
        em: ({ children }) => <em className="italic text-foreground">{children}</em>,
        ul: ({ children }) => <ul className="list-disc pl-5 space-y-1 text-foreground-muted">{children}</ul>,
        ol: ({ children }) => <ol className="list-decimal pl-5 space-y-1 text-foreground-muted">{children}</ol>,
        li: ({ children }) => <li>{children}</li>,
        code: ({ children }) => (
          <code className="bg-app-surface-muted text-primary-strong px-1.5 py-0.5 rounded text-xs font-mono">
            {children}
          </code>
        ),
        blockquote: ({ children }) => (
          <blockquote className="border-l-4 border-border pl-4 italic text-foreground-muted">{children}</blockquote>
        ),
        ...components,
      }}
    >
      {content}
    </ReactMarkdown>
  )
}
