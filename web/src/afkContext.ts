import { createContext, useContext } from 'react'

export type AfkValue = { afk: boolean; toggle: () => void }

export const AfkContext = createContext<AfkValue>({ afk: false, toggle: () => {} })

export const useAfk = () => useContext(AfkContext)
