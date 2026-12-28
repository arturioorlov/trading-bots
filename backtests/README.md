# Strategy experiments

The three Node.js scripts preserve separate momentum, parameter comparison and trade simulation experiments. They reconstruct bars from exchange data, apply trading rules and model order costs. The simulations are historical source material. Their assumptions and exchange interfaces may be outdated.

The source reads `BINGX_API_KEY` and `BINGX_SECRET_KEY` from the environment instead of looking up database credentials. Network requests use the simulated exchange endpoint. The starting amount can be set with `SIMULATED_BALANCE`. The fallback is an illustrative amount. Output files are local and must remain private. No run results are supplied.
