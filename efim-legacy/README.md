# Legacy Strategy Components

Historical Go source for the earlier breakout and scalping strategies, their technical indicators, and position management. This folder contains strategy components and the configuration and logging code they depend on.

The earlier bot could place live orders with operator-provided credentials. These components contain signal and position decisions. Integrations that use them to submit orders can trade real funds. The legacy executable and its service configuration are excluded.

The strategy source was reviewed statically. Build and runtime behavior have not been verified.
