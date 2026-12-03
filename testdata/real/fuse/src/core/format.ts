import Config from './config.ts'
import formatMatches from './formatMatches.ts'
import type { InternalResult, FuseResult } from '../types.ts'

export default function format<T>(
  results: InternalResult[],
  docs: T[],
  {
    includeMatches = Config.includeMatches,
    includeScore = Config.includeScore
  } = {}
): FuseResult<T>[] {
  return results.map((result) => {
    const { idx } = result

    const data: FuseResult<T> = {
      item: docs[idx],
      refIndex: idx
    }

    if (includeMatches) data.matches = formatMatches(result)
    if (includeScore) data.score = result.score

    return data
  })
}
