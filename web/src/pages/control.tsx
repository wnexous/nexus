import { BrowserList } from '@/pages/browsers'
import { EnvironmentList } from '@/pages/environments'
import { PhoneList } from '@/pages/phones'

// The control is the machines agents work with, in one place: the
// environments, the browsers and the phones, each with how it is and what
// turns it on and off. How the agents are is in Now.
export default function Control() {
  return (
    <div className="grid gap-10">
      <section>
        <EnvironmentList />
      </section>
      <section>
        <BrowserList />
      </section>
      <section>
        <PhoneList />
      </section>
    </div>
  )
}
