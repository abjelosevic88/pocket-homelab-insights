// "Not unusual": the person says a payee or a whole category is never
// unusual (rent, taxes, a catch-all, money to family). Kept in their
// settings; Settings → Unusual spending lists them and takes them back.
import { api, V1 } from '../lib/api'
import { useApp } from '../lib/app-context'
import type { Settings } from '../lib/types'
import { MenuButton, useToast } from '../pocket-ui/ui'
import { announceChange } from './Layout'
import { Icon } from './icons'

export function useUnusualSkip() {
  const { settings, setSettings } = useApp()
  const { toast } = useToast()
  const save = async (patch: Partial<Settings>, msg: string) => {
    try {
      const s = await api.put<Settings>(`${V1}/settings`, patch)
      setSettings(s)
      toast(msg)
      announceChange()
    } catch (e) { toast((e as Error).message, 'err') }
  }
  const cats = settings?.unusual_skip_categories || []
  const payees = settings?.unusual_skip_payees || []
  return {
    cats, payees,
    skipPayee: (p: string) => save({ unusual_skip_payees: [...payees, p] }, `Payments to ${p} won't be flagged again`),
    skipCategory: (c: string) => save({ unusual_skip_categories: [...cats, c] }, `${c} won't be flagged again`),
    unskipPayee: (p: string) => save({ unusual_skip_payees: payees.filter(x => x.toLowerCase() !== p.toLowerCase()) }, `Payments to ${p} can be flagged again`),
    unskipCategory: (c: string) => save({ unusual_skip_categories: cats.filter(x => x.toLowerCase() !== c.toLowerCase()) }, `${c} can be flagged again`),
  }
}

export function NotUnusualButton({ payee, category }: { payee: string; category: string }) {
  const k = useUnusualSkip()
  return (
    <MenuButton label="Not unusual" className="btn sm" width={290} items={() => [
      { heading: 'Stop flagging' },
      { label: `Payments to ${payee}`, icon: 'user', onSelect: () => k.skipPayee(payee) },
      ...(category ? [{ label: `Anything in ${category}`, icon: 'tag', onSelect: () => k.skipCategory(category) }] : []),
    ]}>
      <Icon name="check" size={14} />Not unusual
    </MenuButton>
  )
}
