import { MutationCache, QueryCache, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { toast } from 'sonner'
import App from '@/App'
import { Places } from '@/components/places'
import { Toaster } from '@/components/ui/sonner'
import { ApiError } from '@/lib/api'
import './index.css'

function onError(error: Error) {
  if (error instanceof ApiError && error.status === 401) {
    client.setQueryData(['me'], null) // back to the login page
  }
  toast.error(error.message)
}

const client = new QueryClient({
  // a query or a mutation with meta.quiet shows its error itself
  queryCache: new QueryCache({ onError: (error, query) => query.meta?.quiet || onError(error) }),
  mutationCache: new MutationCache({ onError: (error, _v, _c, mutation) => mutation.meta?.quiet || onError(error) }),
  defaultOptions: {
    queries: { retry: (count, error) => !(error instanceof ApiError) && count < 2 },
  },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={client}>
      <BrowserRouter>
        <Places>
          <App />
        </Places>
      </BrowserRouter>
      <Toaster />
    </QueryClientProvider>
  </StrictMode>,
)
