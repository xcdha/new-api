import { useTranslation } from 'react-i18next'

import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'

import {
  formatCachePercent,
  getCacheBarColor,
  type CacheMetrics,
  type CacheMetricsMode,
} from '../lib/cache-metrics'

const CACHE_MODE_KEYS: Record<CacheMetricsMode, string> = {
  declared: 'Total input · declared input total',
  additive: 'Additive · cache read/write listed separately',
  total_write: 'Total input · cache read/write included',
  total_read: 'Total input · cache read included',
  split: 'Itemized · cache hit and miss',
}

function CacheHitDetail({ data }: { data: CacheMetrics }) {
  const { t } = useTranslation()
  const rate = data.rate ?? 0
  const total = data.total ?? 0
  const read = data.read
  const write = data.write
  const plain = data.plain ?? 0
  const number = (value: number) => value.toLocaleString()
  const percent = formatCachePercent(rate, 6)
  const exact =
    Number((rate * 100).toFixed(6)) === rate * 100 ? '=' : '≈'

  const lines: Array<{ label: string; value: number; detail?: boolean }> = [
    { label: t('Plain input'), value: plain },
    { label: t('Cache read'), value: read },
    { label: t('Cache write'), value: write },
    ...data.parts.map(([period, value]) => ({
      label: `↳ ${period} ${t('write')}`,
      value,
      detail: true,
    })),
    { label: t('Input total'), value: total },
  ]

  return (
    <div className='grid gap-2.5 leading-relaxed'>
      <div className='flex items-center justify-between gap-3'>
        <strong className='text-sm'>{t('Cache hit rate')}</strong>
        <strong className='font-mono text-sm tabular-nums'>{percent}</strong>
      </div>
      {data.mode && (
        <div className='text-muted-foreground'>
          {t(CACHE_MODE_KEYS[data.mode])}
        </div>
      )}
      <dl className='grid gap-1 font-mono tabular-nums'>
        {lines.map((line) => (
          <div
            key={line.label}
            className={
              line.label === t('Input total')
                ? 'mt-0.5 flex justify-between gap-3 border-t pt-2 font-semibold'
                : line.detail
                  ? 'text-muted-foreground flex justify-between gap-3 pl-2.5 text-[11px]'
                  : 'flex justify-between gap-3'
            }
          >
            <dt className={line.detail ? '' : 'font-sans'}>{line.label}</dt>
            <dd>{number(line.value)}</dd>
          </div>
        ))}
      </dl>
      <div className='bg-muted rounded-md px-2.5 py-2 [overflow-wrap:anywhere]'>
        <div>{t('Cache read ÷ input total')}</div>
        <div className='mt-0.5 font-mono tabular-nums'>
          {number(read)} ÷ {number(total)} {exact} {percent}
        </div>
      </div>
      <div className='text-muted-foreground'>
        {t(
          'Input total includes plain input, cache read, and cache write; output is excluded.'
        )}
      </div>
    </div>
  )
}

export function CacheHitBar(props: {
  data: CacheMetrics
  mobile?: boolean
}) {
  const { t } = useTranslation()
  const { data, mobile = false } = props
  const rate = data.rate ?? 0
  const percent = formatCachePercent(rate, 2)
  const color = getCacheBarColor(rate)
  const empty = rate === 0

  return (
    <Popover>
      <PopoverTrigger
        render={
          <button
            type='button'
            aria-label={`${t('Cache hit rate')} ${percent}，${t('View details')}`}
            data-cache-rate={percent}
            className='text-foreground focus-visible:ring-ring focus-visible:ring-2 focus-visible:outline-none'
            style={{
              borderRadius: 4,
              display: 'flex',
              alignItems: 'center',
              gap: 6,
              width: mobile ? '100%' : 112,
              maxWidth: '100%',
              minHeight: mobile ? 30 : 22,
              padding: 0,
              cursor: 'pointer',
              background: 'transparent',
              border: 0,
            }}
            onClick={(event) => event.stopPropagation()}
          />
        }
      >
        <span
          aria-hidden='true'
          style={{
            display: 'block',
            flex: '1 1 auto',
            height: mobile ? 7 : 6,
            minWidth: 40,
            borderRadius: 99,
            overflow: 'hidden',
            backgroundColor: empty
              ? color
              : 'color-mix(in srgb, currentColor 12%, transparent)',
            opacity: empty ? 0.32 : 1,
          }}
        >
          <span
            data-cache-fill=''
            style={{
              display: 'block',
              height: '100%',
              width: `${rate * 100}%`,
              borderRadius: 99,
              backgroundColor: color,
            }}
          />
        </span>
        <span
          className='font-mono font-medium tabular-nums'
          style={{
            fontSize: mobile ? 12 : 11,
            whiteSpace: 'nowrap',
            lineHeight: 1.25,
            minWidth: '6ch',
            textAlign: 'right',
          }}
        >
          {percent}
        </span>
      </PopoverTrigger>
      <PopoverContent
        side='top'
        align={mobile ? 'center' : 'start'}
        className='max-h-[min(84dvh,var(--available-height,84dvh))] w-[288px] max-w-[calc(100vw-24px)] overflow-y-auto p-3 text-xs'
        aria-label={t('Cache hit details')}
        onClick={(event) => event.stopPropagation()}
      >
        <CacheHitDetail data={data} />
      </PopoverContent>
    </Popover>
  )
}
