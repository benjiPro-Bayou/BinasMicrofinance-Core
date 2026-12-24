# A new module in the core

1. Add it to `backend/core/modules.yaml` with the modules it may call. Calls go
   down, never in a circle.
2. Make the folder `backend/core/internal/<module>/`:

   ```
   <module>.go     what others may call, and Actions()
   events.go       events it sends
   internal/
     domain/       rules, no database
     service/      steps and transactions
     store/        SQL
     api/          HTTP handlers
   ```

3. Add its tables in `backend/core/migrations/NNNN_<module>_what.sql`, in a
   schema with the name of the module. Give the program only the rights it needs.
4. Write its operations in `contracts/api/core.yaml` first, each with `x-action`,
   and run `make generate`.
5. Add its actions to `Catalogue()` in `core/internal/app`.
6. Change data only inside `change.Runner.Do`.
