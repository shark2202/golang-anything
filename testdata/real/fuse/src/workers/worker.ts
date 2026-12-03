/// <reference lib="webworker" />

import Fuse from '../core/index.ts'
import Config from '../core/config.ts'
import { createIndex } from '../tools/FuseIndex.ts'
import { ExtendedSearch } from '../search/index.ts'
import { compileObjectLeaf } from '../search/extended/objectQuery.ts'
import TokenSearch from '../search/token/index.ts'
import register, { registerObjectCompiler } from '../core/register.ts'
import type { Expression } from '../types.ts'

// Register all search plugins so the worker supports full features. The worker
// script is a SEPARATE entry from src/entry.ts with its own module graph, so the
// object-query compiler must be registered here too, or object queries would
// fail inside the worker even though they work on the main thread.
if (process.env.EXTENDED_SEARCH_ENABLED) {
  register(ExtendedSearch)
  registerObjectCompiler(compileObjectLeaf)
}
if (process.env.TOKEN_SEARCH_ENABLED) {
  register(TokenSearch)
}

Fuse.createIndex = createIndex
Fuse.config = Config

type WorkerMessage =
  | { id: number; method: 'init'; args: [any[], any] }
  | { id: number; method: 'search'; args: [string | Expression, any?] }
  | { id: number; method: 'add'; args: [any] }
  | { id: number; method: 'setCollection'; args: [any[]] }

let fuse: Fuse<any> | null = null

self.onmessage = (e: MessageEvent<WorkerMessage>) => {
  const { id, method, args } = e.data

  try {
    let result: any

    switch (method) {
      case 'init': {
        const [docs, options] = args
        fuse = new Fuse(docs, options)
        result = true
        break
      }
      case 'search': {
        result = fuse!.search(args[0], args[1])
        break
      }
      case 'add': {
        fuse!.add(args[0])
        result = true
        break
      }
      case 'setCollection': {
        fuse!.setCollection(args[0])
        result = true
        break
      }
    }

    self.postMessage({ id, result })
  } catch (err: any) {
    self.postMessage({ id, error: err.message })
  }
}
