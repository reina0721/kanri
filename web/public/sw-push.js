self.addEventListener('push', (event) => {
  let payload = { title: 'Kanri', body: '', url: '/' }
  if (event.data) {
    try {
      const parsed = event.data.json()
      if (parsed && typeof parsed === 'object') {
        payload = {
          title: parsed.title || 'Kanri',
          body: parsed.body || '',
          url: parsed.url || buildTargetUrl(parsed),
        }
      }
    } catch {
      payload.body = event.data.text()
    }
  }

  event.waitUntil(
    self.registration.showNotification(payload.title, {
      body: payload.body,
      icon: '/favicon.svg',
      badge: '/favicon.svg',
      data: { url: payload.url || '/' },
    }),
  )
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const targetUrl =
    (event.notification && event.notification.data && event.notification.data.url) || '/'

  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((clientList) => {
      for (const client of clientList) {
        if ('focus' in client) {
          client.focus()
          if ('navigate' in client && targetUrl) {
            return client.navigate(targetUrl)
          }
          return client
        }
      }
      if (self.clients.openWindow) {
        return self.clients.openWindow(targetUrl)
      }
      return undefined
    }),
  )
})

function buildTargetUrl(data) {
  if (data.spaceId && data.nodeId) {
    const base = `/s/${encodeURIComponent(data.spaceId)}/node/${encodeURIComponent(data.nodeId)}`
    if (data.kind && String(data.kind).startsWith('comment.') && data.resourceId) {
      return `${base}?commentId=${encodeURIComponent(data.resourceId)}`
    }
    return base
  }
  if (data.spaceId) {
    return `/s/${encodeURIComponent(data.spaceId)}`
  }
  return '/'
}
