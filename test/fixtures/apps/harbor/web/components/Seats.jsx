"use client";
import { useState } from "react";
export function Seats({ price }) {
  const [n, setN] = useState(1);
  return (<p><button onClick={() => setN(n + 1)}>Add a seat</button> <output>{n} for €{n * price}</output></p>);
}
