# What OpenSim 0.9.3 needs to run; the release itself is mounted by run.sh.
FROM mcr.microsoft.com/dotnet/runtime:8.0
RUN apt-get update && apt-get install -y --no-install-recommends libgdiplus && rm -rf /var/lib/apt/lists/*
