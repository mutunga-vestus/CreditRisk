## CreditRisk
- A loan-origination application for Kenyan lenders. Customers submit loan applications, receive AI-assisted credit assessments, and view eligible loan amounts and repayment schedules. Staff manage approvals, disbursements, and repayments.

## Features
- Customer registration, authentication, and profile management.
- Credit risk assessment using XGBoost.
- Loan eligibility and maximum amount calculation.
- Risk-based interest rates and repayment schedules.
- Loan application and staff approval workflow.
- Loan disbursement and repayment tracking.
- Invoice generation (HTML and PDF).
- PostgreSQL database integration.
- Docker support.

## Tech Stack
- Backend: Go
- Machine Learning: Python, FastAPI, XGBoost, Scikit-learn
- Frontend: HTML, CSS, JavaScript, Tailwind CSS
- Database: PostgreSQL
- Deployment: Docker, Docker Compose

## Model Performance
- The model was trained on the German Credit Risk dataset.

| Model     |Precision| Recall | F1 Score|
|:----------|:-------:|:------:|--------:|
|`Logist Regression`|0.55 | 0.78|0.65|
|`Random Forest`|0.91|0.74|0.82|
|`XGBoost`|0.88|0.78|0.83|

- The application uses a calibrated XGBoost model with a classification threshold of 0.75.

## Project Stracture
CreditRisk/
├── backend/       # Go backend and API
├── frontend/      # HTML templates and static assets
├── analysis/      # Model training and FastAPI service
├── data/          # Dataset and database schema
└── docker-compose.yml

## Getting Started
1. Requirements
- Docker and Docker compose
2. Run with Docker:
- docker compose up --build
3. Open the application at:
- http://localhost:8080
4. Run Tests
- o test ./...

## Configuration
# Create a .env file
- DATABASE_URL – PostgreSQL connection.
- ML_API_URL – Machine learning service URL.
- ML_API_KEY – Optional API authentication.
- ADMIN_REGISTRATION_CODE – Staff registration access.
- SMTP_HOST, SMTP_USER, SMTP_PASS – Email configuration.

## Limitations
- The model uses a public dataset, not Kenyan borrower data.
- Currency scaling is adjusted for demonstration and is not statistically validated.
- M-Pesa payments are not integrated; repayments are recorded manually.
- The application is a prototype and is not production-ready.
- Regulatory compliance and security hardening are required before real-world lending.

# Note: Credit decisions are model-based estimates and should not be used as the sole basis for actual lending decisions.

## License
- For education use only.